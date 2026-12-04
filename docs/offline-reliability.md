# Offline and Reliability

Phase 10 closes the offline POS loop and makes checkout replay safe.

## Offline app shell

The SvelteKit client registers `/sw.js` in production. The service worker:

- pre-caches the shell and `/offline.html`;
- serves navigations network-first with cached-page/offline fallback;
- caches hashed app assets cache-first;
- caches the POS read surface (`/sales/products`, `/features`,
  `/settings/configurations`) so the terminal can render after an offline
  reload.

The static manifest makes the app installable. Mutations are never cached.

## Offline checkout queue

Only `POST /sales/checkout` is queued while offline. Other writes fail instead
of being silently replayed later. A queued mutation:

1. receives a client-generated `Idempotency-Key`;
2. is stored in IndexedDB with timestamp ordering;
3. replays once on startup and on each reconnect;
4. keeps retrying on network/auth/throttle/server errors;
5. drops deterministic 4xx client errors so one bad entry cannot wedge the
   queue.

Queue replay is serialized in the browser, so opening multiple app tabs cannot
run two sync passes against the same entries. Replay requests carry
`X-Offline-Replay` so a failed replay is not enqueued again.

## Backend idempotency

Migration `0019_offline_idempotency` adds `orders.idempotency_key` with a unique
`(user_id, idempotency_key)` partial index. With `OFFLINE_IDEMPOTENCY=true` and
an `Idempotency-Key` header:

- first checkout creates the order (201);
- a duplicate returns 200 with `replayed: true` and `Idempotent-Replayed: true`;
- stock and ledger postings are not repeated;
- a different key creates a new checkout.

The order number now includes nanosecond precision, eliminating the old
same-second collision for repeated checkouts by the same cashier.

The flag defaults off. Without it, the header is ignored for backward
compatibility.

## Rollout

1. Apply migration 0019.
2. Enable `OFFLINE_IDEMPOTENCY=true` in one installation.
3. Queue a checkout offline, reconnect, and verify one order/one stock
   deduction.
4. Broaden rollout after the offline acceptance script passes.

## Out of scope

- Offline returns, stock adjustments, transfers, and purchasing.
- Multi-terminal conflict resolution/merge UI.
- Offline authentication changes.
