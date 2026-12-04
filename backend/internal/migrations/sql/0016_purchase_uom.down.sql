DROP INDEX IF EXISTS public.idx_purchase_order_items_unit;
ALTER TABLE public.purchase_order_items DROP COLUMN IF EXISTS base_received_quantity;
ALTER TABLE public.purchase_order_items DROP COLUMN IF EXISTS base_ordered_quantity;
ALTER TABLE public.purchase_order_items DROP COLUMN IF EXISTS unit_factor;
ALTER TABLE public.purchase_order_items DROP COLUMN IF EXISTS unit_id;
