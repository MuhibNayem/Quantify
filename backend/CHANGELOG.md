# Changelog

All notable changes to the Quantify backend are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Phase 12] 2026-11-02 — Enterprise security & operations

### Added

- AES-256-GCM field-level encryption for user/customer/supplier PII and notification addresses, with deterministic email/phone encryption for uniqueness and exact lookup.
- Startup backfill for legacy plaintext PII and removal of PII-bearing global search documents.
- Migration `0021_pii_retention` with `users.deactivated_at` and retention index.
- Daily deactivated-user retention job, deactivation endpoint, manual operations endpoints, Keycloak identity removal, session revocation, MFA/notification cleanup, local anonymization, and `PII_PURGE` audit.
- Application-database backup CronJob in the backend Helm chart.
- `scripts/phase12-dr-drill.sh` for app DB, Keycloak DB, and MinIO restore validation with RTO/RPO reporting.
- PII, retention, and DR evidence plus updated security/data-retention/runbook documentation.

## [Identity] 2026-10-31 — Keycloak-native registration, recovery, and OTP

### Changed

- Registration now creates keyless Keycloak identities with `VERIFY_EMAIL` and `UPDATE_PASSWORD` required actions and sends Keycloak's hosted verification email. The local profile is created unverified for RBAC/approval only.
- Customer provisioning uses the same verified-email flow instead of a random server-generated password.
- Forgot-password sends a Keycloak `UPDATE_PASSWORD` action email (15 minutes); unverified identities receive the verification link. The app no longer stores reset tokens.
- MFA enrollment writes a Keycloak `otp` credential; login passes the code to Keycloak's password grant as `totp`; disable requires the current password and a fresh code. Legacy app-owned TOTP migrates after its next successful check.
- Added ADR 0004 and updated identity, security, architecture, retention, runbook, and cutover documentation.
- Keycloak bootstrap ensures the login action-email redirect URIs from `APP_PUBLIC_URL`.

### Removed

- App-owned password reset endpoint behavior (`410 Gone`) and dead managed-user password creation path.

## [Identity] 2026-10-31 — Keycloak role and permission synchronization

### Added

- Complete role-catalogue mirror: every local role and permission is mirrored to Keycloak; permissions use managed `permission.<name>` realm roles and app roles use Keycloak composites.
- Startup/periodic reconciliation (`ROLE_SYNC_ENABLED`, `ROLE_SYNC_INTERVAL`) with `POST /api/v1/roles/sync` and `GET /api/v1/roles/sync/status`.
- User role changes now update Keycloak mappings, remove stale managed roles, and invalidate that user's opaque sessions.
- Custom-role resolution during login, filtering Keycloak permission composites.
- Strict role-name validation, reserved permission namespace, permission-ID validation, and role sync metrics.
- Provisioner service account now receives `manage-realm` for role CRUD; documented in ADR 0003.

## [Phase 11] 2026-10-31 — Scale & efficiency

### Added

- Configurable database pool (`DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME`, `DB_CONN_MAX_IDLE_TIME`) with validation and Helm/Compose/env examples.
- Migration `0020_scale_indexes`: trigram catalog search, FEFO batch selection, order history, inventory movement, ledger, audit, notification, and user-list indexes.
- Short-TTL read caches for POS products (5 s) and settings (30 s, invalidated on update), plus nil-safe Redis helpers.
- Capped result sizes for products, sales orders, returns, purchase orders, stocktakes, AR, and AP lists.
- `scripts/phase11-load-test.sh` and `docs/performance.md` with reproducible load-test guidance.

### Fixed

- Readiness probes now query `schema_migrations` directly instead of constructing a golang-migrate driver per probe, which could exhaust the database connection pool under probe bursts.
- API rate-limit rejections now return HTTP 429 through the shared error handler instead of an empty 200.

## [Phase 0] 2026-10-30 — Enterprise guardrails

### Added

- Accepted ADRs for the Keycloak auth architecture and deployment-controlled phase flags.
- Frozen threat model, data-retention policy, and rollback snapshot procedure.
- `AUTH_PROVIDER`, `PRICING_ENGINE`, `UOM_PURCHASING`, and `OFFLINE_IDEMPOTENCY` flags with safe defaults, validation, environment examples, Compose/Helm wiring, and a read-only `GET /api/v1/features` endpoint.
- CI gates for frontend type check/build, migration up/down/up, OpenAPI generated-file drift, and gitleaks secret scanning.

### Changed

- Regenerated `api/docs.go`, `api/swagger.json`, and `api/swagger.yaml` from current handler annotations (152 paths).
- Added the missing `domain` import/typing needed for swagger generation in barcode and finance handlers.

### Security

- The historical `ZAI_API_KEY` in `ai-service/.env` (commit `c15d24d`) was revoked. The dead fingerprint is recorded in `.gitleaksignore`; the full-history secret scan is green.

## [Phase 7] 2026-XX-XX — Documentation

### Added

- **P7.T2** `docs/business_logic.md` — RBAC model, checkout/return/bulk-import flows, loyalty tiers, Order.TaxAmount. Explicitly documents single-tenant scope (no multi-tenancy/RFID).
- **P7.T3** `docs/architecture.md` — Handler→Service→Repository diagram, DI container, ADRs, Mermaid deployment topology, request lifecycle.
- **P7.T4** `docs/security.md` — STRIDE-lite threat model, controls, key rotation runbook, secret handling.
- **P7.T5** `docs/runbook.md` — Incident response (Postgres/Redis/RabbitMQ/MinIO down), deploy/rollback procedures.
- **P7.T6** `README.md` + `docs/README.md` — Accurate env var table, dev quickstart, test commands, doc links.

## [Phase 6] 2026-XX-XX — Test coverage

### Added

- **P6.T1** `test/integration/db.go` — testcontainers Postgres helper for integration tests.
- **P6.T2-T7** Integration tests: checkout→return→refund, bulk import e2e, PO receive, alert consumer, permission cache, webhook factory.
- **P6.T8** Property-based tests (rapid): promotion resolver hierarchy, refund math non-negativity, tax round-trip.

## [Phase 5] 2026-XX-XX — Operations & observability

### Added

- **P5.T1+T2** `GET /ready` endpoint checks DB, Redis, AMQP, MinIO; returns 503 with failed list. `/health` remains liveness-only.
- **P5.T3** Prometheus collectors: `http_requests_total`, `http_request_duration_seconds`, `cache_hits_total`, `cache_misses_total`, `jobs_processed_total`, `payments_processed_total`, `alerts_fired_total`. HTTP metrics middleware wired.
- **P5.T6** `X-Request-ID` middleware generates/propagates request IDs.
- **P5.T7** OpenTelemetry tracing via OTLP (opt-in via `OTLP_ENDPOINT`).
- **P5.T8** `.github/workflows/ci.yml` — test, vet, lint, gosec, docker build.
- **P5.T9** Dockerfile: non-root user, HEALTHCHECK, pinned entrypoint.
- **P5.T10** `docs/log-shipping.md` — Vector + Loki and Fluent Bit examples.

### Changed

- **P5.T5** All `fmt.Print*` in handlers/services replaced with structured `logrus` logging.

## [Phase 4] 2026-XX-XX — Architectural overhaul

### Added

- **P4.T2** `internal/app/container.go` — typed Container holding wired repos/services/handlers/infra. Bootstrap builds it once.
- **P4.T3** `internal/repository/interfaces.go` — interfaces for all 9 repos; services depend on interfaces, not concrete types.
- **P4.T5** `golang-migrate` adopted. `migrations/0001_init.up.sql` (38 tables), `0002_seed.up.sql` (permissions/roles/settings). `cmd/migrator` rewritten.
- **P4.T11** OpenAPI spec regenerated from handler annotations. 136 paths, 165 operations, 82 schema definitions. `swag init` produces `api/docs.go`, `swagger.json`, `swagger.yaml`.
- **P4.T12** Webhook integration registry. Shopify/QuickBooks stubs. `POST /webhooks/:name` dispatches; unknown → 404.
- **P4.T13** `koanf` replaces hand-rolled `getEnv`. Config loads from TOML file + env overrides. `config.example.toml` created.
- **P4.T15** RabbitMQ topology constants centralized in `topology.go`.
- **P4.T17** `CORS_ALLOWED_ORIGINS` env var drives CORS middleware.
- **P4.T18** Loyalty tier thresholds read from `system_settings`.

### Changed

- **P4.T1** `router.SetupRouter` accepts `*app.Container`; inline construction removed.
- **P4.T4** `repository.DB` singleton removed; all access via Container or function params.
- **P4.T6** In-code seeding removed; `0002_seed.up.sql` is the source of truth.
- **P4.T7** `AutoMigrate` gated by `APP_ENV=dev`.
- **P4.T8** `reporting_repository.go` (1089 LOC) split into `sales_reports.go`, `inventory_reports.go`, `financial_reports.go`, `crm_reports.go`.
- **P4.T9** `sales_service.go` split into `checkout.go`, `stock_allocator.go`, `loyalty.go`, `pricing.go`, `promotion_resolver.go`.
- **P4.T10** `return_handler.go` split into `request_return.go`, `process_return.go`.
- **P4.T14** All `gin.H{"error": ...}` replaced with `c.Error(appErrors.NewAppError(...))`.
- **P4.T16** Consumer cancel funcs captured and invoked on `Stop()`.

## [Phase 3] 2026-XX-XX — Correctness fixes

### Breaking

- **P3.T11** WebSocket `?token=<jwt>` query parameter is now ignored. Clients **must** send `{"type":"auth","token":"<JWT>"}` as the first message within 5 seconds of connection, or the connection is closed. Frontend must update before deploy. (`internal/handlers/websocket.go`)

### Changed

- **P3.T1** Bulk import consumer no longer auto-finalizes. After validating a CSV, the job is set to `PENDING_CONFIRMATION`. The `POST /bulk/products/import/:jobId/confirm` endpoint is now the only path that creates products. (`internal/consumers/bulk_consumer.go`)
- **P3.T2** Bulk confirm is idempotent: a second confirm call on a `COMPLETED` job is a no-op, and `finalizeImport` uses `ON CONFLICT DO NOTHING` so re-running can't trip unique-constraint errors on `products.sku`. (`internal/consumers/bulk_consumer.go`)
- **P3.T3** Heatmap report's timezone is now read into a Go variable and bound as a query parameter (`?`) instead of being interpolated via `fmt.Sprintf`. Added `isValidTimezone` defense-in-depth: only `[A-Za-z0-9/_+-]` allowed; invalid values fall back to `UTC`. (`internal/repository/reporting_repository.go`)
- **P3.T4** `repository.WriteAudit(ctx, db, entry)` added. Audit rows now emitted (best-effort, logged on failure) for: checkout discounts ≥ 10%, settings updates (with `{old, new}` JSON details), role permission grants. `GetVoidDiscountAuditReport` will now return data. (`internal/repository/audit_log.go`, `internal/services/sales_service.go`, `internal/repository/settings.go`, `internal/repository/role_repository.go`)
- **P3.T5** `GetBasketAnalysisReport(start, end, page, limit)` now paginates. Response envelope: `{items, total, page, limit}`. Default limit 20, max 100. The cache key includes page/limit. (`internal/repository/reporting_repository.go`, `internal/handlers/reports.go`)
- **P3.T6** Customer-insights report now reports `GrossRevenue`, `TotalRefunded`, and `NetRevenue` (the last subtracting APPROVED returns). A customer with $50k sales and $40k refunds is no longer shown as a VIP. (`internal/repository/reporting_repository.go`)
- **P3.T7** `Order.Subtotal`, `Order.TaxAmount`, `Order.TotalAmount` persisted at checkout. Tax-rate drift across the order's lifetime is no longer a problem; reports can sum per-order tax directly. (`internal/domain/orders.go`, `internal/services/sales_service.go`)
- **P3.T8** `GetSalesTrends` now supports explicit `iso_week` (default, Monday-start) and `calendar_week` (Sunday-start) modes in addition to legacy `weekly`/`daily`/`monthly`. Unknown values return `unsupported groupBy: %s`. The same timezone-injection defense as P3.T3 is applied. (`internal/repository/reporting_repository.go`, `internal/requests/report_request.go`)
- **P3.T9** `ListAllOrders` paginated. Response: `{data, total, page, limit}`. Default limit 50, max 200. No longer reads the entire `orders` table into memory. (`internal/handlers/sales.go`)
- **P3.T10** `User.AfterFind` now explicitly clears `RoleName` when the `Role` association isn't preloaded, instead of leaving a stale value. (`internal/domain/models.go`)
- **P3.T12** Per-user alert opt-out. New `UserNotificationSubscription(user_id, type, enabled)` model. Endpoints `PUT/GET /users/:id/notifications/subscriptions[/:type]`. The alert consumer's `loadSubscribedUsers` excludes users with `enabled=false` for the alert type. (`internal/domain/models.go`, `internal/handlers/notifications.go`, `internal/consumers/alert_consumer.go`)

### Notes

- P3.T13 (CRM identifier-leak fix) was already addressed in P2.T13.

- **Per-order tax amount** `Order` now persists `Subtotal` (pre-tax, post-promo-discount) and `TaxAmount` (the tax portion captured at checkout) alongside `TotalAmount` (post-tax, post-loyalty-discount). `applyTax` returns the post-tax total and the tax amount separately so the order row can store both. Downstream reporting no longer has to derive tax from `total / (1 + rate)`. The discount audit hook now uses the pre-tax subtotal instead of the post-tax total, which previously caused the recorded pre-discount subtotal to include tax. (`internal/domain/orders.go`, `internal/services/sales_service.go`)
- **Basket analysis response** `GET /reports/basket-analysis` now accepts `page` and `limit` query parameters and returns the pagination envelope `{items, total, page, limit}`. Default limit is 20. This replaces the legacy flat-array response and is a breaking change for existing consumers. (`internal/repository/reporting_repository.go`, `internal/services/reporting_service.go`, `internal/handlers/reports.go`)

### Breaking

- **WebSocket auth: `?token` query parameter removed (first-message auth only).** The `GET /ws` endpoint no longer accepts a JWT via the `?token=` query parameter. Any `?token=` value is **ignored entirely** (a `logrus.Warn` is emitted server-side so operators can spot un-updated clients). After the WebSocket upgrade, the client MUST send a first message with the shape `{"type":"auth","token":"<JWT>"}`; the server validates the JWT, resolves the user's role/permissions, and replies with `{"type":"auth_ok"}` once auth succeeds. If the first message is missing, malformed, has the wrong `type`, or carries an invalid token, the server closes the connection without registering the client. Additionally, if the client does not send a valid first-message auth within **5 seconds** of the upgrade, the connection is closed. **The frontend must be updated to send first-message auth before this change is deployed**, otherwise live notifications will silently stop working. (`internal/handlers/websocket.go`)

## [Phase 1] 2026-XX-XX — Security hardening

### Changed

- **P1.T1** Random AI agent password generated at first boot; no hard-coded bcrypt hash in source. Password printed once via logrus at seed time. (`internal/migrations/seed_ai_user.go`)
- **P1.T2** SSLCommerz IPN callback now verifies the **MD5 signature** per the actual gateway protocol (with `store_passwd=<md5(store_password)>` as a signed parameter and `&` as separator). Replaces the previous "string status check" and the earlier wrong HMAC-SHA512 attempt. Transaction persistence restored. Single env var `SSLCOMMERZ_STORE_PASSWORD` is now used for both outgoing auth and IPN verification. (`internal/services/payment_service.go`, `internal/handlers/payment.go`)
- **P1.T3** WebSocket connections require an `Origin` header matching the configured allowlist (env `WS_ALLOWED_ORIGINS`, default `http://localhost:5173`). Empty origins are rejected. (`internal/handlers/websocket.go`, `internal/config/config.go`)
- **P1.T4** Refresh token TTL is now configurable via `REFRESH_TOKEN_TTL` env var (Go duration format, default `720h` = 30 days). Replaces the previous hard-coded 10-year TTL. Boot fails if the value is not parseable. (`internal/handlers/user.go`, `internal/config/config.go`)
- **P1.T5** Permission cache TTL reduced from 1 hour to 60 seconds, and `InvalidateRoleCache` is now called from every mutation path (`AssignPermissions`, `UpdateRole`). Affected users' CSRF tokens are also rotated. (`internal/repository/role_repository.go`, `internal/repository/role_repository_ext.go`, `internal/middleware/permission.go`)
- **P1.T6** AI agent user is created with `IsActive=false`. Operator must call `PUT /users/:id/approve` to enable. (`internal/migrations/seed_ai_user.go`)
- **P1.T8** `.gitignore` extended to cover `.env.local` and `.env.*.local`. `.env.example` documented as template only. (`backend/.gitignore`, `backend/.env.example`)
- **P1.T9** `LoadConfig` now fails fast on boot if any critical secret is empty or matches a known default value (`my_secret_key`, `my_refresh_secret_key`, `minioadmin`, `minioadmin4321`, `secret`, `changeme`, `password`, `12345`). (`internal/config/config.go`)
- **P1.T10** After `AssignPermissions` / `UpdateRole`, all CSRF tokens for affected users are revoked. The user must acquire a new CSRF token on their next request. (`internal/auth/csrf.go`, `internal/repository/role_repository.go`, `internal/repository/role_repository_ext.go`)
- **P1.T11** Global search now uses Postgres `websearch_to_tsquery('english', ?)`, replacing the previous unsafe `to_tsquery` with string concatenation. User input containing `:`, `&`, etc. no longer breaks the query. (`internal/repository/search.go`)
- **P1.T12** Notification handlers (`ListNotifications`, `GetUnreadNotificationCount`, `MarkNotificationAsRead`, `MarkAllNotificationsAsRead`) reject requests when `user_id` is missing from the Gin context (returns 401). Ownership-checked routes cannot be silently bypassed. (`internal/handlers/notifications.go`)
- **P1.T13** Alert consumer fetches subscribed users via `JOIN roles ON roles.id = users.role_id WHERE roles.name IN (?)`. The previous `users.role IN (?)` query referenced a column removed by an earlier migration and was returning 0 rows — no alerts were being delivered. (`internal/consumers/alert_consumer.go`)

### Added

- **P1.T14** `SecurityHeaders()` Gin middleware sets `Strict-Transport-Security`, `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Content-Security-Policy`, `Permissions-Policy` on every response. (`internal/middleware/security_headers.go`)

### Removed

- **P1.T7** `backend/gen_hash.go` helper (printed bcrypt of `Admin@1234`) deleted. Use a programmatic `bcrypt.GenerateFromPassword` instead.

### Security notes

- The historical hard-coded AI agent password was removed and revoked. The AI service now authenticates through Keycloak client credentials and never reads a local password.
- Operators upgrading an existing deployment must set `SESSION_SECRET`, MinIO keys, `SSLCOMMERZ_STORE_PASSWORD`, and `RABBITMQ_URL` to non-default values, otherwise the backend will refuse to start.
- The committed `backend/server` and `backend/cmd/server/server` binaries still contain the old AI agent password hash and should be rebuilt (`go build ./cmd/server`) before deployment.

## [Phase 2] 2026-XX-XX — Data integrity

### Changed

- **P2.T1** Stock transfer now updates batch quantities inside a single transaction: FEFO deduction from the source batches with `FOR UPDATE` row lock, increment-or-create at the destination, plus the existing audit and transfer-record rows. The previous implementation wrote audit rows but never touched `batches`, so aggregate stock was unchanged after a transfer. (`internal/services/stock_transfer_service.go`, `internal/handlers/inventory.go`)
- **P2.T2** Refund computation now uses additive tax on the subtotal: `(unitPrice × qty) + (unitPrice × qty × taxRate)`, rounded to cents. Replaces the multiplicative `× (1 + taxRate/100)` formula. (`internal/handlers/return_handler.go`)
- **P2.T3** Loyalty point reversal on a return is now proportional to `(returnedQty / orderedQty)` rather than `int(refundAmount × earningRate)`. A `PointsRedeemed` of 50 on a 10-qty line reverses 5 points on a 1-qty return, not 5 × earningRate × refund. (`internal/handlers/return_handler.go`)
- **P2.T5** PO receive now inserts a `StockAdjustment(Type=STOCK_IN, ReasonCode=PURCHASE)` row per received item, inside the same transaction as the Batch creation. Previously only a `Batch` was written, leaving the audit trail incomplete. (`internal/services/purchase_order_service.go`)
- **P2.T6** `CreateFromSuggestion` re-fetches the product with `FOR UPDATE` inside the same transaction and uses the current `PurchasePrice` (not the suggestion's snapshot). When the price has drifted since the suggestion was generated, a `logrus.Warn` records the delta. `ReorderSuggestion.SnapshotPrice` is captured at suggestion creation for the audit trail. (`internal/services/replenishment_service.go`, `internal/services/purchase_order_service.go`, `internal/domain/models.go`)
- **P2.T7** Vendor returns now validate that every `BatchID` in the request belongs to the claimed `ProductID`. A mismatched BatchID returns an error before any state mutation. (`internal/services/vendor_return_service.go`)
- **P2.T10** Stock adjustment reads (`currentQuantity` sum and `batchesToUpdate`) now use `SELECT … FOR UPDATE` row locks inside the transaction. A concurrency test fires 50 simultaneous -5 adjustments against a single batch and asserts the final quantity is exactly 750. (`internal/handlers/stock.go`)
- **P2.T11** `UpdatePurchaseOrder` now diffs and reconciles items in place inside a transaction, preserving `ReceivedQuantity` for already-received lines. The previous implementation deleted all items and recreated them, silently losing received quantities. (`internal/services/purchase_order_service.go`)
- **P2.T12** Cron alert scan now wraps each product's processing in a `recover()` block. A panic for one product no longer blocks subsequent products. Failures are logged via `logrus.WithField("product_id", …).Errorf`. (`internal/handlers/alerts.go`)
- **P2.T13** `GetCustomer` now returns a uniform `404 {"error":"customer not found"}` for every missing identifier (id, email, phone, username). The previous behavior stopped at the first match and varied the response shape per lookup path, enabling account enumeration via phone-number probes. (`internal/handlers/crm.go`)
- **P2.T14** `GetChurnRisk` now accepts email, phone, or username in the `:identifier` path param, not just numeric IDs. (`internal/handlers/crm.go`)
- **P2.T15** `PUT /settings` now validates the value against a typed descriptor map (`tax_rate_percentage` must be 0–100, `currency` must be a 3-letter code, etc.) and rejects unknown setting keys. Previously any string was accepted, even for numeric settings. (`internal/handlers/settings.go`)
- **P2.T16** Dead first pass in `GetProductPerformanceAnalytics` removed (had a typo that would have made the function fail if it had been reached). The second pass is now correct — the missing `suppliers.id as supplier_id` column was restored to its `SELECT` and `GROUP BY` clauses. (`internal/repository/reporting_repository.go`)

### Added

- **P2.T4** Vendor return state machine: `Create` defaults to `PENDING` (no stock movement); `Approve` records `ApprovedBy`/`ApprovedAt`; `Complete` transitions PENDING → COMPLETED with stock deduction and `STOCK_OUT` audit; `Cancel` transitions PENDING → CANCELLED without stock changes. Invalid transitions return 409. New routes: `POST /replenishment/returns/:id/{approve,complete,cancel}`. (`internal/services/vendor_return_service.go`, `internal/handlers/replenishment.go`)
- **P2.T8** `ResolvePromotion()` extracted from `calculateItemDiscount` into `internal/services/promotion_resolver.go`. Pinned by 4 property tests: product scope beats subcategory beats category; ties broken by `Priority`, then `DiscountValue`. Empty list returns `nil`. (`internal/services/promotion_resolver.go`, `internal/services/sales_service.go`)
- **P2.T9** `CheckoutRequest.RegisterLocationID *uint` field added. When set, stock is deducted from that location's batches instead of the product's default location. FEFO allocation and `FOR UPDATE` locking now apply per-location. Falls back to the product's `LocationID` when unset. (`internal/requests/stock_request.go`, `internal/services/sales_service.go`)

### Migration notes

- The new `ReorderSuggestion.SnapshotPrice` column is added by `AutoMigrate` on next boot (Phase 4 will switch to versioned SQL migrations).
- New vendor-return state requires existing rows to have a valid status. If `PurchaseReturn.Status` is `COMPLETED` from before this change, the new transitions still work (COMPLETED is a valid terminal state).
