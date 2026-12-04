# Phase 0 Readiness

- Status: Complete
- Freeze date: 2026-10-30
- Owner: Platform engineering
- Approval: standing goal `complete phase 0 for enterprise production quality`
- Production change: none. This phase only adds guardrails and documentation.
- Historical secret: the committed `ZAI_API_KEY` in `ai-service/.env`
  (commit `c15d24d`) was revoked. Its dead fingerprint is recorded in
  `.gitleaksignore`; the full-history scan is green.

## Scope

Phase 0 freezes the architecture and establishes the controls needed before
Phases 1–12 can ship safely:

- identity and session architecture;
- threat model and residual-risk ownership;
- data-retention policy;
- deployment-controlled feature flags;
- CI quality, migration, OpenAPI, and secret gates;
- rollback snapshot procedure.

## Frozen decisions

| Decision | Record |
| :--- | :--- |
| Keycloak per installation, dedicated database, app-owned UI, opaque sessions | [ADR 0001](./adr/0001-auth-architecture.md) |
| Four phase flags read at startup and exposed read-only | [ADR 0002](./adr/0002-feature-flags.md), [feature-flags.md](./feature-flags.md) |
| Trust boundaries, STRIDE review, residual risks | [threat-model.md](./threat-model.md) |
| Retention for identity, sessions, audit, backups, logs | [data-retention.md](./data-retention.md) |
| Pre-cutover business, Keycloak, Redis, and MinIO snapshots | [rollback-snapshots.md](./rollback-snapshots.md) |

## Feature flags

| Flag | Default | Endpoint field |
| :--- | :--- | :--- |
| `AUTH_PROVIDER` | removed in Phase 5 | — |
| `PRICING_ENGINE` | `false` | `pricingEngine` |
| `UOM_PURCHASING` | `false` | `uomPurchasing` |
| `OFFLINE_IDEMPOTENCY` | `false` | `offlineIdempotency` |

`GET /api/v1/features` returns the effective values. Phase 5 removed
`AUTH_PROVIDER` when the legacy path was deleted.

## CI gates

| Gate | Where | Blocking |
| :--- | :--- | :--- |
| Go build, vet, tests | `ci.yml` lint/test | yes |
| Frontend type check and build | `ci.yml` frontend | yes |
| Migration up/down from an empty database | `ci.yml` migrations | yes |
| OpenAPI generated-file drift | `ci.yml` openapi-drift | yes |
| Secret scan | `ci.yml` security-scan | yes |
| gosec, govulncheck, Trivy, SBOM, cosign | `ci.yml`, `security.yml` | yes for CRITICAL/HIGH |
| Integration tests | `ci.yml` integration-test | yes |

Local equivalents:

```bash
make check
make check-migrations DATABASE_URL="postgres://user:password@localhost:5432/inventory_db_test?sslmode=disable"
make check-openapi
make scan-secrets
```

## Rollback readiness

The operator must take the snapshots in
[rollback-snapshots.md](./rollback-snapshots.md) before any cutover. The
rollback runbook is [runbook.md §3](./runbook.md#3-rollback-procedure). A
restore is not considered proven until it has been rehearsed in staging and the
duration recorded.

## No-production-change attestation

No production deployment, production migration, secret rotation, or customer
data change was performed during Phase 0. The work is repository-only and was
verified with local unit, build, Helm, Compose, and migration checks.

## Exit checklist

- [x] Auth architecture frozen in an accepted ADR.
- [x] Threat model frozen with trust boundaries and residual-risk owners.
- [x] Data-retention policy documented.
- [x] All four feature flags implemented, defaulted safely, validated, and exposed read-only.
- [x] Frontend CI gate added.
- [x] Migration up/down CI gate added.
- [x] OpenAPI drift CI gate added and generated artifacts refreshed.
- [x] Secret scan CI gate added.
- [x] Full-history secret scan green; revoked fingerprint recorded in `.gitleaksignore`.
- [x] Rollback snapshot procedure documented.
- [x] No production changes performed.
- [x] CI workflow definitions validated with actionlint; local equivalents pass.

The restore drill is a Phase 12 DR gate; Phase 0 requires the snapshot procedure
to be documented, not executed. It remains an explicit residual risk in
[threat-model.md](./threat-model.md).
