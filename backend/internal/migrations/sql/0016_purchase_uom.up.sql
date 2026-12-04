ALTER TABLE public.purchase_order_items
  ADD COLUMN IF NOT EXISTS unit_id bigint;
ALTER TABLE public.purchase_order_items
  ADD COLUMN IF NOT EXISTS unit_factor numeric(14,4) NOT NULL DEFAULT 1;
ALTER TABLE public.purchase_order_items
  ADD COLUMN IF NOT EXISTS base_ordered_quantity numeric(14,4) NOT NULL DEFAULT 0;
ALTER TABLE public.purchase_order_items
  ADD COLUMN IF NOT EXISTS base_received_quantity numeric(14,4) NOT NULL DEFAULT 0;

UPDATE public.purchase_order_items
SET base_ordered_quantity = ordered_quantity,
    base_received_quantity = received_quantity,
    unit_factor = 1
WHERE base_ordered_quantity = 0 AND base_received_quantity = 0;

CREATE INDEX IF NOT EXISTS idx_purchase_order_items_unit
  ON public.purchase_order_items (unit_id);
