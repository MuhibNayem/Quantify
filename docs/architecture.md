# Architecture

This document describes how the Quantify backend is structured, the decisions
that shaped it, and how it is deployed. For business rules see
[business_logic.md](./business_logic.md); for operations see
[runbook.md](./runbook.md).

The backend is a Go (1.25) monolith built on Gin, backed by PostgreSQL, a Redis
cluster, RabbitMQ, and MinIO object storage. A separate Python `ai-service`
provides forecasting and churn prediction.

---

## 1. Layered overview

The code follows a strict **Handler → Service → Repository** layering. Handlers
decode HTTP, services hold business logic and transactions, repositories own
SQL/GORM access.

```mermaid
flowchart TB
    subgraph Edge
        R[Router / Middleware]
    end

    subgraph "HTTP layer (internal/handlers)"
        H[Handlers]
    end

    subgraph "Business layer (internal/services)"
        S[Services]
    end

    subgraph "Data layer (internal/repository)"
        REPO[Repositories]
    end

    subgraph "Async (internal/consumers)"
        C[Consumers]
    end

    subgraph Infrastructure
        PG[(PostgreSQL)]
        RD[(Redis cluster)]
        MQ[[RabbitMQ]]
        MIO[(MinIO)]
        KC[(Keycloak)]
        KCDB[(Keycloak PostgreSQL)]
    end

    R --> H
    H --> S
    H --> REPO
    S --> REPO
    C --> S
    C --> REPO
    REPO --> PG
    REPO --> RD
    H --> MQ
    C --> MQ
    H --> MIO
    C --> MIO
    H --> KC
    KC --> KCDB
```

Key packages under `backend/internal/`:

| Package | Responsibility |
| :--- | :--- |
| `config` | koanf-based config loading (defaults → TOML → env), validation. |
| `bootstrap` | Wires the dependency graph, starts server/consumers/cron, graceful shutdown. |
| `app` | The typed `Container` holding all repos/services/handlers/clients. |
| `router` | Route table + middleware chain. |
| `middleware` | Auth, CSRF, permission, security headers, metrics, request ID, error handler. |
| `handlers` | HTTP handlers (thin). |
| `services` | Business logic and DB transactions. |
| `repository` | GORM data access + Redis caching. |
| `consumers` | RabbitMQ consumers (bulk, alert, reporting). |
| `message_broker` | RabbitMQ connection + topology constants. |
| `domain` | GORM models. |
| `websocket` | Real-time notification hub. |
| `storage` | MinIO uploader abstraction. |
| `integrations` | Webhook registry (Shopify, QuickBooks stubs). |
| `keycloak` | Server-side Keycloak client: direct-grant verification, Admin API provisioning, password resets, userinfo. |
| `telemetry` / `metrics` | OpenTelemetry tracing + Prometheus metrics. |

---

## 2. Dependency injection container

`internal/app/container.go` defines a single `Container` struct that holds the
entire wired graph: infrastructure clients (`DB`, `Redis`, `AMQP`, `Hub`,
`Uploader`), every repository, every service, and every handler.

`bootstrap.NewApp` (`internal/bootstrap/app.go`) builds the container **once**,
then hands it to `router.SetupRouter(c)`. This replaced ad-hoc package-level
globals and inline construction inside the router, so tests can inject fakes and
the wiring is explicit and inspectable in one place.

### Bootstrap sequence

1. Init OpenTelemetry tracer (only if `OTLP_ENDPOINT` is set).
2. `repository.InitDB` → GORM connection. Optionally populate the search index
   when `RUN_MIGRATIONS=true`.
3. Seed roles and the AI agent user (idempotent).
4. Init Redis, RabbitMQ, session keys, WebSocket hub, MinIO uploader.
5. Construct repositories → services → handlers into the `Container`.
6. Register webhook integrations (Shopify, QuickBooks).
7. Build the cron scheduler and the Gin router; create the `http.Server`.

`App.Run` starts cron, the HTTP server, and the consumers, then blocks on the
context. `App.Stop` performs graceful shutdown: cancel consumer subscriptions
first (so AMQP loops exit before the broker connection closes), shut down the
HTTP server with a 10s timeout, stop cron, flush the tracer, and close DB /
Redis / AMQP.

### Background workers

| Worker | Trigger | Purpose |
| :--- | :--- | :--- |
| Bulk consumer | RabbitMQ `bulk.import` / `bulk.import.confirm` / `bulk.export` | CSV import validation/finalize, export. Runs `CONSUMER_CONCURRENCY` workers. |
| Alert consumer | RabbitMQ `alert.triggered` | Fan out alerts to subscribed users (respecting per-user opt-outs). |
| Reporting consumer | RabbitMQ `report.generate` | Generate report jobs asynchronously. |
| Cron `@every 5m` | Scheduler | `CheckAndTriggerAlerts` (low stock, expiry, etc.). |
| Cron `@daily` | Scheduler | `GenerateDailySalesSummary`. |

---

## 3. Architecture Decision Records (ADRs)

### ADR-1: Router consumes a DI container (P4.T1, P4.T2)

**Context.** The router previously constructed repositories, services, and
handlers inline and relied on package-level DB globals, making the wiring hard
to test and reason about.

**Decision.** Introduce `app.Container`, build it once in bootstrap, and pass it
to `SetupRouter(c *app.Container)`. Every route reads its handler from the
container.

**Consequences.** Wiring is explicit and centralized; handlers are injectable in
tests. The route table is still a single large function — extracting per-domain
group files under `internal/router/groups/` is a planned follow-up and has not
landed yet.

### ADR-2: golang-migrate for schema changes (P4.T5, P4.T7)

**Context.** GORM `AutoMigrate` ran on every boot, which is unsafe in
production (no down migrations, no version tracking, risk of drift).

**Decision.** Adopt `golang-migrate` with versioned SQL files under
`backend/internal/migrations/sql/`. A dedicated `cmd/migrator` CLI applies them:

```bash
go run ./cmd/migrator -cmd up      -dsn "$DATABASE_URL"
go run ./cmd/migrator -cmd down    -dsn "$DATABASE_URL"
go run ./cmd/migrator -cmd version -dsn "$DATABASE_URL"
```

`AutoMigrate` is now **gated by `APP_ENV=dev`**; production/staging boot logs
"AutoMigrate skipped; run cmd/migrator to apply migrations" and does not touch
the schema. Seed data (roles, permissions, settings) lives in
`0002_seed.up.sql`.

**Consequences.** Schema changes are reviewable, reversible, and versioned.
Operators must run the migrator as part of deployment (see
[runbook.md](./runbook.md)).

### ADR-3: koanf-based configuration (P4.T13)

**Context.** Config came from scattered `os.Getenv` calls with implicit
defaults and no validation.

**Decision.** Load config with koanf in precedence order: **built-in defaults →
optional TOML file → environment variables** (`internal/config/config.go`).
`LoadConfig` validates critical config and **fails fast** if a required secret
is missing or set to a known default value.

**Consequences.** All settings are typed and documented in one struct; bad
config is caught at boot rather than at runtime. See
[security.md](./security.md) for the secret-validation list.

### ADR-4: Confirmation-gated bulk import (P3.T1, P3.T2)

**Context.** The import consumer used to create products immediately on
validation, with no review step and no idempotency.

**Decision.** Split import into validate (`→ PENDING_CONFIRMATION`) and confirm
(`→ COMPLETED`) stages, with the confirm endpoint as the only product-creation
path. Confirm is idempotent and uses `ON CONFLICT DO NOTHING`.

**Consequences.** Operators preview validation results and new entities before
committing; re-runs are safe. See [business_logic.md §4](./business_logic.md).

---

## 4. Deployment topology

The reference deployment is Docker Compose (`docker-compose.yml`). The Redis
cluster is initialized by a one-shot `redis-init` job; the backend waits on
healthy Postgres, RabbitMQ, Redis init, Keycloak, and the Keycloak bootstrap
job.

```mermaid
flowchart LR
    subgraph Clients
        FE[Web client :5173]
    end

    subgraph "Docker network"
        BE[backend :8080]
        AI[ai-service :8000]
        PG[(postgres :5432)]
        subgraph "Redis cluster"
            R1[redis1]
            R2[redis2]
            R3[redis3]
        end
        MQ[[rabbitmq :5672 / mgmt :15672]]
        MIO[(minio :9000 / console :9001)]
        KC[keycloak :8081]
        KCDB[(keycloak-db :5434)]
        PROM[prometheus :9092]
        GRAF[grafana :3001]
    end

    FE -->|HTTPS/WS| BE
    BE --> PG
    BE --> R1 & R2 & R3
    BE --> MQ
    BE --> MIO
    BE <-->|REST| AI
    BE <-->|OIDC + Admin API| KC
    KC --> KCDB
    PROM -->|scrape /metrics| BE
    GRAF --> PROM
```

| Service | Image / build | Notes |
| :--- | :--- | :--- |
| backend | `./backend` | Go API + consumers + cron. Resource-limited (0.5 CPU / 512M). |
| ai-service | `./ai-service` | Python (Poetry). Talks to backend via `BACKEND_URL`; authenticates as the AI agent user. |
| db | `postgres:15-alpine` | Healthchecked with `pg_isready`. |
| redis1/2/3 | `redis:7.0` | Cluster mode, `redis-init` creates the cluster with 0 replicas. |
| rabbitmq | `rabbitmq:3-management-alpine` | AMQP + management UI. |
| minio | `minio/minio` | Object storage for imports/exports/report files. |
| keycloak | `docker/keycloak` | Identity provider; realm, clients, roles, SMTP, metrics. |
| keycloak-db | `postgres:16-alpine` | Dedicated identity database, isolated from business data. |
| prometheus / grafana | official images | Metrics + dashboards (provisioned from `grafana/`). |

Observability: the backend exposes `/metrics` (Prometheus) and, when
`OTLP_ENDPOINT` is set, exports OTel traces. `/health` and `/ready` are
liveness/readiness probes; `/ready` checks DB, Redis, AMQP, and MinIO.

---

## 5. Request lifecycle

A typical authenticated, permission-guarded request flows through the middleware
chain defined in `router.SetupRouter`:

```mermaid
sequenceDiagram
    participant C as Client
    participant MW as Middleware chain
    participant H as Handler
    participant S as Service
    participant DB as Postgres
    participant RD as Redis

    C->>MW: HTTP request
    MW->>MW: RequestID()
    MW->>MW: otelgin (trace)
    MW->>MW: Metrics()
    MW->>MW: CORS
    MW->>MW: SecurityHeaders()
    MW->>MW: ErrorHandler()
    MW->>MW: AuthMiddleware (opaque Redis session)
    MW->>MW: CSRFMiddleware (unsafe methods)
    MW->>MW: RequirePermission (Admin bypass / Redis-cached perms)
    MW->>H: dispatch
    H->>S: invoke business operation
    S->>DB: transaction (FOR UPDATE locks, writes)
    S->>RD: read/invalidate caches
    S-->>H: result / error
    H-->>MW: JSON or c.Error(AppError)
    MW-->>C: response (normalized error envelope)
```

Notes:

- **Public routes** (`/health`, `/ready`, `/metrics`, `/ws`, `/swagger`,
  `/payment/*`, `/webhooks/*`, `GET /features`, `POST /auth/login`,
  `POST /auth/login/mfa`, `POST /auth/oidc/exchange`, `POST /auth/register`,
  `POST /auth/forgot-password`, `POST /auth/reset-password`,
  `POST /auth/refresh`, `POST /auth/logout`) skip auth. The legacy
  `/users/login` and `/users/register` handlers were deleted in Phase 5; there
  is no local password or JWT login path.
- **Auth** accepts the opaque `__Host-quantify_session` HttpOnly cookie
  (`quantify_session` in development) and resolves it in Redis. API clients can
  use a Keycloak Bearer access token, validated against discovery/JWKS,
  issuer, expiry, and audience; the subject is resolved through userinfo when
  the access token is lightweight. Keycloak access tokens never reach browser
  JavaScript.
- **Sessions** are 256-bit opaque handles; Redis stores the complete session
  payload encrypted with AES-GCM under a `v1:` envelope, keyed by `sha256(id)`.
  The SPA receives only the user, permissions, and the non-secret double-submit
  CSRF token.
- **Keycloak** owns passwords, verified registration, password recovery,
  brute-force protection, password policy, and account state. The SvelteKit
  pages own the visible sign-in and registration forms; they call
  `/api/v1/auth/*`, and the backend calls Keycloak server-side. Email links open
  Keycloak's hosted `VERIFY_EMAIL`, `UPDATE_PASSWORD`, and recovery action pages.
- **Second factor** is a Keycloak `otp` credential. The backend writes it through
  the Admin API after verifying one code, and login passes the code to Keycloak's
  password grant as `totp`. A legacy app-owned TOTP credential is migrated on its
  next successful use. Enforced roles receive a restricted session until
  enrollment finishes.
- **Password recovery** asks Keycloak to send a single-use, 15-minute
  `UPDATE_PASSWORD` action email. The password never reaches Quantify, and no
  app reset token is stored.
- **Rate limiting** is Redis-backed per client IP: a global budget plus a
  stricter budget for login/register/recovery/MFA.
- **CSRF** is enforced only on `POST/PUT/PATCH/DELETE` and validates a
  per-user `X-CSRF-Token`.
- **Errors** are funneled through `c.Error(appErrors.NewAppError(...))` and
  rendered by `ErrorHandler` into a consistent envelope; handlers do not write
  ad-hoc error JSON.
- **Real-time**: state-changing operations broadcast over the WebSocket hub to
  clients subscribed by permission (e.g. `returns.manage`, `pos.view`).

---

## 6. Related documents

- [business_logic.md](./business_logic.md)
- [security.md](./security.md)
- [runbook.md](./runbook.md)
- Backend changelog: `backend/CHANGELOG.md`
