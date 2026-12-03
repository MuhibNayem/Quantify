# Phase 10 Scope and Acceptance

- Phase: 10 — Offline and reliability
- Status: local Docker/runtime and repository acceptance complete
- Evidence: [phase-10-evidence/](./phase-10-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| Offline app shell | Service worker + offline fallback + manifest | production build contains `/sw.js`, `/offline.html`, manifest |
| POS read cache | Service worker caches products/features/settings GETs | build/static inspection |
| Durable checkout queue | IndexedDB queue, timestamp order, serialized replay | client check/build |
| Safe queue scope | Only checkout queued; other writes fail offline | API/client inspection |
| Replay idempotency | `Idempotency-Key` + `orders.idempotency_key` unique index | live replay test |
| Duplicate protection | 200 replay, no duplicate stock/ledger | live stock/order count |
| Network-failure recovery | Transport errors queue the same key and replay | client code path |
| Unique order numbers | Nanosecond order number generation | unit idempotency test |
| Feature flag | `OFFLINE_IDEMPOTENCY` off by default | config tests |

## Out of scope

- Offline returns, stock adjustments, transfers, and purchasing.
- Multi-terminal conflict resolution/merge UI.
- Offline authentication changes.
- Staging/production deployment; the owner handles infrastructure after all
  phases.

## Reproduce

```bash
cd backend && go test ./... && go test -tags=integration ./test/integration -count=1
cd client && pnpm run check && pnpm run build
```

With the local stack, `OFFLINE_IDEMPOTENCY=true`, and Keycloak credentials:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
bash scripts/phase10-offline-idempotency-acceptance.sh
```
