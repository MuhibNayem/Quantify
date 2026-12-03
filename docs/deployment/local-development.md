# Local Development

Run the full Quantify stack on your machine with Docker Compose.

---

## Prerequisites

| Tool | Version | Purpose |
| :--- | :--- | :--- |
| Docker Desktop | ≥ 4.x | Containers + Compose |
| Make | ≥ 4.x | Task runner |
| Go | ≥ 1.24 | Backend builds, migrations |
| Python | ≥ 3.11 | AI service (optional, runs in container) |
| Git | ≥ 2.x | Source control |

Docker Desktop must be running with at least **8 GB RAM** and **4 CPUs**
allocated (the full stack runs ~15 containers).

---

## First-time setup

```bash
# 1. Clone and enter the repo
git clone <repo-url> && cd Quantify

# 2. Create environment files
cp .env.example .env
cp backend/.env.example backend/.env
# Create ai-service/.env with your API keys if needed

# 3. One-command setup (pulls images, starts stack, runs migrations)
./scripts/setup.sh
```

Or step by step:

```bash
make dev        # docker compose up -d --build
make migrate    # apply schema migrations
make seed       # insert sample users/data
```

---

## Starting services

```bash
make dev        # start (or rebuild) all services
make dev-logs   # follow logs for all services
```

The override file `docker-compose.override.yml` is applied automatically and
enables:

- **Hot reload** for the backend (`go run`) and AI service (`uvicorn --reload`)
- **Debug ports**: backend Delve `:2345`, AI service debugpy `:5678`
- Anonymous Grafana admin access

---

## Running migrations

```bash
make migrate
```

This runs the Go migrator against the Compose database:

```bash
docker compose exec backend go run ./cmd/migrator \
  -dsn "postgres://user:password@db:5432/inventory_db?sslmode=disable" \
  -cmd up
```

Check the current version:

```bash
docker compose exec backend go run ./cmd/migrator \
  -dsn "postgres://user:password@db:5432/inventory_db?sslmode=disable" \
  -cmd version
```

Revert one migration:

```bash
docker compose exec backend go run ./cmd/migrator \
  -dsn "postgres://user:password@db:5432/inventory_db?sslmode=disable" \
  -cmd down
```

---

## Identity setup

The application owns the visible sign-in, registration, and account screens.
Keycloak is called server-side by the backend and hosts the verification,
password-creation, and password-reset action pages reached from email links.
`/login` itself remains the app screen.

```bash
# Required root .env values
KEYCLOAK_DB_PASSWORD=...
KEYCLOAK_ADMIN_PASSWORD=...
KEYCLOAK_BACKEND_CLIENT_SECRET=...
KEYCLOAK_PROVISIONER_CLIENT_SECRET=...
KEYCLOAK_AI_CLIENT_SECRET=...
SESSION_SECRET=...
```

Bearer/JWKS validation is enabled when `OIDC_ISSUER_URL` is set. The issuer
must be reachable from the backend and must match the issuer inside tokens. For
local Bearer testing, set `KEYCLOAK_HOSTNAME=http://keycloak:8080` and
`OIDC_ISSUER_URL=http://keycloak:8080/realms/quantify`; leave
`OIDC_ISSUER_URL` empty for the normal app-session-only flow. Production
requires an absolute `https` issuer.

Start the identity stack and run the one-shot bootstrap:

```bash
docker compose up -d --build keycloak-db keycloak
docker compose up -d keycloak-bootstrap
docker compose logs -f keycloak-bootstrap
```

Verify discovery and JWKS:

```bash
curl -fsS http://localhost:8081/realms/quantify/.well-known/openid-configuration
curl -fsS http://localhost:8081/realms/quantify/protocol/openid-connect/certs
```

The first human registration becomes an active Admin. Later self-registered
accounts are Staff or Customer and stay pending until an administrator approves
them from the Users page. MFA is optional and can be enabled under
Settings → Security → Two-step verification.

The admin console is for development only. In production it is not exposed by
the public ingress.

---

## Seeding data

```bash
make seed       # runs scripts/seed-db.sh
```

Inserts two users (idempotent, `ON CONFLICT DO NOTHING`):

| Email | Password | Role |
| :--- | :--- | :--- |
| `admin@quantify.local` | `admin123` | admin |
| `test@quantify.local` | `test123` | user |

---

## Accessing services

| Service | URL | Default credentials |
| :--- | :--- | :--- |
| Backend API | http://localhost:8080 | — |
| AI Service | http://localhost:8001 | — |
| Swagger UI | http://localhost:8080/swagger | — |
| Grafana | http://localhost:3001 | admin / password |
| Prometheus | http://localhost:9092 | — |
| Alertmanager | http://localhost:9093 | — |
| Loki | http://localhost:3100 | — |
| pgAdmin | http://localhost:5050 | admin@quantify.local / password |
| RabbitMQ Management | http://localhost:15672 | user / password |
| MinIO Console | http://localhost:9001 | minioadmin4321 / minioadmin4321 |
| Mailhog | http://localhost:8025 | — |
| Keycloak (OIDC) | http://localhost:8081 | — |
| Keycloak Admin | http://localhost:8081/admin | admin / `KEYCLOAK_ADMIN_PASSWORD` |
| Keycloak Management | http://localhost:9005 | health / metrics |
| Keycloak PostgreSQL | localhost:5434 | keycloak / `KEYCLOAK_DB_PASSWORD` |
| PostgreSQL | localhost:5432 | user / password |
| PostgreSQL Replica | localhost:5433 | user / password |
| Redis Cluster | localhost:6379–6381 | redispass |

All ports are configurable via `.env` (see `.env.example`).

---

## Stopping services

```bash
make dev-down   # stop containers, keep volumes
make clean      # stop + remove volumes + prune images (destructive)
```

---

## Running tests

```bash
make test               # unit tests (Go + Python)
make test-integration   # integration tests (requires Docker)
make lint               # golangci-lint + ruff
```

---

## Troubleshooting

### Port already in use

```bash
lsof -i :8080   # find the process
```

Change the port in `.env` (e.g. `BACKEND_PORT=8081`) and restart.

### Keycloak won't start

```bash
docker compose logs --tail=100 keycloak keycloak-db
curl -fsS http://localhost:9005/health/ready
```

`--optimized` requires an image built with the same database options. The
repository image is built with `KC_DB=postgres`; do not override `KC_DB` at
runtime. If the realm volume is stale after a realm edit, recreate the identity
database with `docker compose down -v` (destroys all local data).

### Login succeeds but the app session is not sent over HTTP

Cookies are `Secure` whenever `APP_ENV` is not `dev`/`test`. Use HTTPS, or set
`APP_ENV=dev` for a plain-HTTP local run.

### Redis cluster won't form

```bash
docker compose up -d redis-init   # re-run the cluster initializer
docker compose exec redis1 redis-cli -a redispass cluster info
```

Look for `cluster_state:ok`.

### Backend won't start — config validation failure

The backend **fails fast** if critical secrets are missing or set to known
defaults (`password`, `minioadmin4321`, etc.). Update `backend/.env` with
non-default values for:

- `SESSION_SECRET`
- `MINIO_ACCESS_KEY_ID` / `MINIO_SECRET_ACCESS_KEY`
- `SSLCOMMERZ_STORE_PASSWORD`
- `RABBITMQ_URL`

Generate secrets: `openssl rand -base64 48`

### Database connection refused

```bash
docker compose ps db
docker compose logs --tail=50 db
docker compose exec db pg_isready -U user -d inventory_db
```

### Full reset

```bash
make clean      # removes all volumes — all data is lost
make dev
make migrate
make seed
```

---

## Related

- [Operations runbook](../runbook.md) — incident response procedures
- [Architecture](../architecture.md) — system design
- [Security](../security.md) — secret handling
