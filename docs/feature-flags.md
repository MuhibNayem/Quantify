# Feature Flags

Phase 0 introduced deployment-controlled flags. They default to the safe value
for an existing installation and are read at process start. Flags are not
secrets and are exposed read-only at `GET /api/v1/features`.

`AUTH_PROVIDER` was removed in Phase 5 when the legacy local-auth path was
deleted; authentication is always Keycloak/OIDC.

| Flag | Default | Phase | Purpose |
| :--- | :--- | :--- | :--- |
| `PRICING_ENGINE` | `false` | 6 | Enables customer/quantity/contract prices from price books and direct customer rates. Off keeps catalog pricing. See [pricing-engine.md](./pricing-engine.md). |
| `UOM_PURCHASING` | `false` | 7 | Enables purchase-order/receiving units and base-stock conversion. Off keeps base-unit purchasing. See [purchasing-uom.md](./purchasing-uom.md). |
| `OFFLINE_IDEMPOTENCY` | `false` | 10 | Enables client order IDs and idempotency keys for offline replay. Off rejects duplicate replay by the existing path. |

## Rollout rules

1. Change one flag at a time in the deployment configuration.
2. Restart the backend; flags are read from configuration, not hot-reloaded.
3. Verify `GET /api/v1/features` reports the intended value.
4. Run the phase-specific smoke tests before advancing to the next environment.
5. Roll back by restoring the previous flag value and restarting the backend.
   Flags do not change schema on their own.

## Configuration

Environment variables are the source of truth:

```text
PRICING_ENGINE=false
UOM_PURCHASING=false
OFFLINE_IDEMPOTENCY=false
```

The flags are also present in `backend/.env.example`, the root `.env.example`,
Compose, and the Helm backend ConfigMap. Production overrides belong in the
deployment secret/config store, not in source control.

## Validation

- Boolean flags default to `false` and are parsed by the same koanf loader as
  every other setting.
- The read-only endpoint is public because it contains no tenant data and lets
  the SPA hide unfinished surfaces during a phased rollout.
