DROP INDEX IF EXISTS public.idx_orders_stock_oversold;
DROP INDEX IF EXISTS public.idx_orders_offline_order_ref;
DROP INDEX IF EXISTS public.idx_orders_offline_terminal_id;

ALTER TABLE public.orders
  DROP COLUMN IF EXISTS reconciliation_notes,
  DROP COLUMN IF EXISTS stock_oversold,
  DROP COLUMN IF EXISTS offline_order_ref,
  DROP COLUMN IF EXISTS offline_terminal_id;
