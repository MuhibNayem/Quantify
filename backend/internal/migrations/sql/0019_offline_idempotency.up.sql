ALTER TABLE public.orders
  ADD COLUMN IF NOT EXISTS idempotency_key text;
ALTER TABLE public.orders
  ADD COLUMN IF NOT EXISTS idempotency_hash text;

CREATE UNIQUE INDEX IF NOT EXISTS idx_orders_user_idempotency
  ON public.orders (user_id, idempotency_key)
  WHERE idempotency_key IS NOT NULL;
