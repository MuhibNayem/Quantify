-- Offline POS reconciliation metadata & Allow-and-Flag oversell tracking on orders.
ALTER TABLE public.orders
  ADD COLUMN IF NOT EXISTS offline_terminal_id varchar(64) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS offline_order_ref varchar(80) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS stock_oversold boolean NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS reconciliation_notes text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_orders_offline_terminal_id
  ON public.orders (offline_terminal_id)
  WHERE offline_terminal_id <> '';

CREATE INDEX IF NOT EXISTS idx_orders_offline_order_ref
  ON public.orders (offline_order_ref)
  WHERE offline_order_ref <> '';

CREATE INDEX IF NOT EXISTS idx_orders_stock_oversold
  ON public.orders (stock_oversold)
  WHERE stock_oversold = true;
