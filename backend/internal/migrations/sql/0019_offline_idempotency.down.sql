DROP INDEX IF EXISTS public.idx_orders_user_idempotency;
ALTER TABLE public.orders DROP COLUMN IF EXISTS idempotency_hash;
ALTER TABLE public.orders DROP COLUMN IF EXISTS idempotency_key;
