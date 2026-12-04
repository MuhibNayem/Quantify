# Phase 10 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-11-01
- Scope: [phase-10-scope.md](./phase-10-scope.md)
- Evidence: [phase-10-evidence/](./phase-10-evidence/)
- Production change: none. Local Compose and a disposable Postgres migration target were used.

## Delivered

- Production service worker, offline fallback page, installable manifest, cached
  POS read surface, and offline app-shell reload.
- IndexedDB checkout queue restricted to safe POS writes, serialized replay,
  startup/reconnect sync, and transport-error recovery.
- `Idempotency-Key` checkout replay with a database unique
  `(user_id, idempotency_key)` index and duplicate response metadata.
- Nanosecond order numbers close the same-second collision exposed by the
  replay test.
- `OFFLINE_IDEMPOTENCY` remains off by default.

## Live evidence

`docs/phase-10-evidence/offline-idempotency-live.log`:

```text
PASS first-offline-care-checkout
PASS duplicate-replay-deduplicated
PASS replay-does-not-double-deduct-stock
PASS distinct-key-creates-new-checkout
OFFLINE_IDEMPOTENCY_ACCEPTANCE=PASS
EXIT_OFFLINE_ACCEPTANCE=0
```

The same key returned 200/replayed and left exactly one order with stock
deducted once; a distinct key created a second order.

`docs/phase-10-evidence/migration-check.log` records migration up/down/up
reaching version 19 with `EXIT_MIGRATIONS=0`.

## Residual risks

- Offline stock adjustments, returns, transfers, and purchasing remain
  unsupported.
- A replay that conflicts with current stock is dropped as a deterministic 4xx;
  an operator conflict-resolution UI is future work.
- Service-worker cache versioning is manual; bump `quantify-shell-v1` when the
  shell contract changes.
- Staging/production cutover remains with the owner.
