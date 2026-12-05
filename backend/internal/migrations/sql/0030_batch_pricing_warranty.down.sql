DROP TABLE IF EXISTS public.warranty_claim_events;
DROP TABLE IF EXISTS public.warranty_claims;
DROP TABLE IF EXISTS public.warranties;
DROP TABLE IF EXISTS public.product_serials;
DROP TABLE IF EXISTS public.product_suppliers;
ALTER TABLE public.products
    DROP COLUMN IF EXISTS warranty_days,
    DROP COLUMN IF EXISTS warranty_type,
    DROP COLUMN IF EXISTS warranty_provider,
    DROP COLUMN IF EXISTS warranty_terms,
    DROP COLUMN IF EXISTS serial_tracking;
ALTER TABLE public.order_items DROP COLUMN IF EXISTS serial_numbers;
ALTER TABLE public.order_item_batches DROP COLUMN IF EXISTS unit_price, DROP COLUMN IF EXISTS mrp;
ALTER TABLE public.batches
    DROP COLUMN IF EXISTS supplier_id,
    DROP COLUMN IF EXISTS purchase_order_id,
    DROP COLUMN IF EXISTS purchase_order_item_id,
    DROP COLUMN IF EXISTS received_unit_cost,
    DROP COLUMN IF EXISTS selling_price,
    DROP COLUMN IF EXISTS mrp;
