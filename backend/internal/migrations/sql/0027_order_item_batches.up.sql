-- 0027_order_item_batches
-- Which batch each sold line was drawn from, and at what cost.

CREATE TABLE IF NOT EXISTS public.order_item_batches (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    order_item_id bigint NOT NULL REFERENCES public.order_items(id) ON DELETE CASCADE,
    product_id bigint NOT NULL,
    batch_id bigint NOT NULL,
    batch_number text NOT NULL,
    quantity numeric(18,6) NOT NULL,
    unit_cost numeric(14,4) NOT NULL DEFAULT 0,
    expiry_date timestamptz
);
CREATE INDEX IF NOT EXISTS idx_order_item_batches_order_item_id ON public.order_item_batches (order_item_id);
CREATE INDEX IF NOT EXISTS idx_order_item_batches_product_id ON public.order_item_batches (product_id);
CREATE INDEX IF NOT EXISTS idx_order_item_batches_batch_id ON public.order_item_batches (batch_id);
CREATE INDEX IF NOT EXISTS idx_order_item_batches_deleted_at ON public.order_item_batches (deleted_at);
