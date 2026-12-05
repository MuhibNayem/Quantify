-- 0030_batch_pricing_warranty
-- Batch-level selling price/MRP and purchase lineage, supplier price lists,
-- serial/IMEI tracking, warranty certificates and the claims workflow.

ALTER TABLE public.batches
    ADD COLUMN IF NOT EXISTS supplier_id bigint,
    ADD COLUMN IF NOT EXISTS purchase_order_id bigint,
    ADD COLUMN IF NOT EXISTS purchase_order_item_id bigint,
    ADD COLUMN IF NOT EXISTS received_unit_cost numeric(14,4) DEFAULT 0,
    ADD COLUMN IF NOT EXISTS selling_price numeric(14,4),
    ADD COLUMN IF NOT EXISTS mrp numeric(14,4);
CREATE INDEX IF NOT EXISTS idx_batches_supplier_id ON public.batches (supplier_id);
CREATE INDEX IF NOT EXISTS idx_batches_purchase_order_id ON public.batches (purchase_order_id);
-- Existing batches: the current cost is the best record of what was paid.
UPDATE public.batches SET received_unit_cost = unit_cost WHERE received_unit_cost = 0 OR received_unit_cost IS NULL;

ALTER TABLE public.order_item_batches
    ADD COLUMN IF NOT EXISTS unit_price numeric(14,4) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS mrp numeric(14,4);

ALTER TABLE public.order_items
    ADD COLUMN IF NOT EXISTS serial_numbers text DEFAULT '';

ALTER TABLE public.products
    ADD COLUMN IF NOT EXISTS warranty_days bigint DEFAULT 0,
    ADD COLUMN IF NOT EXISTS warranty_type text DEFAULT '',
    ADD COLUMN IF NOT EXISTS warranty_provider text DEFAULT '',
    ADD COLUMN IF NOT EXISTS warranty_terms text DEFAULT '',
    ADD COLUMN IF NOT EXISTS serial_tracking text DEFAULT 'none';

CREATE TABLE IF NOT EXISTS public.product_suppliers (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    product_id bigint NOT NULL,
    supplier_id bigint NOT NULL,
    supplier_sku text DEFAULT '',
    unit_id bigint,
    unit_factor numeric(18,6) NOT NULL DEFAULT 1,
    price numeric(14,4) NOT NULL DEFAULT 0,
    min_order_qty numeric(18,6) NOT NULL DEFAULT 0,
    lead_time_days bigint NOT NULL DEFAULT 0,
    is_preferred boolean NOT NULL DEFAULT false,
    last_purchase_price numeric(14,4),
    last_purchased_at timestamptz,
    notes text DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_product_suppliers_product_id ON public.product_suppliers (product_id);
CREATE INDEX IF NOT EXISTS idx_product_suppliers_supplier_id ON public.product_suppliers (supplier_id);
CREATE INDEX IF NOT EXISTS idx_product_suppliers_is_preferred ON public.product_suppliers (is_preferred);
CREATE INDEX IF NOT EXISTS idx_product_suppliers_deleted_at ON public.product_suppliers (deleted_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_product_supplier_unit
    ON public.product_suppliers (product_id, supplier_id, COALESCE(unit_id, 0)) WHERE deleted_at IS NULL;
-- Seed the list from each product's current default supplier and cost.
INSERT INTO public.product_suppliers (created_at, updated_at, product_id, supplier_id, unit_factor, price, is_preferred)
SELECT now(), now(), p.id, p.supplier_id, 1, COALESCE(p.purchase_price, 0), true
FROM public.products p
WHERE p.deleted_at IS NULL AND p.supplier_id IS NOT NULL AND p.supplier_id <> 0
  AND NOT EXISTS (SELECT 1 FROM public.product_suppliers ps WHERE ps.product_id = p.id AND ps.supplier_id = p.supplier_id AND ps.deleted_at IS NULL);

CREATE TABLE IF NOT EXISTS public.product_serials (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    product_id bigint NOT NULL,
    serial_number text NOT NULL,
    secondary_id text DEFAULT '',
    batch_id bigint,
    supplier_id bigint,
    purchase_order_id bigint,
    status text NOT NULL DEFAULT 'in_stock',
    order_id bigint,
    order_item_id bigint,
    sold_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_product_serial ON public.product_serials (product_id, serial_number);
CREATE INDEX IF NOT EXISTS idx_product_serials_status ON public.product_serials (status);
CREATE INDEX IF NOT EXISTS idx_product_serials_batch_id ON public.product_serials (batch_id);
CREATE INDEX IF NOT EXISTS idx_product_serials_supplier_id ON public.product_serials (supplier_id);
CREATE INDEX IF NOT EXISTS idx_product_serials_purchase_order_id ON public.product_serials (purchase_order_id);
CREATE INDEX IF NOT EXISTS idx_product_serials_order_id ON public.product_serials (order_id);
CREATE INDEX IF NOT EXISTS idx_product_serials_order_item_id ON public.product_serials (order_item_id);
CREATE INDEX IF NOT EXISTS idx_product_serials_deleted_at ON public.product_serials (deleted_at);

CREATE TABLE IF NOT EXISTS public.warranties (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    warranty_number text NOT NULL,
    order_id bigint NOT NULL,
    order_number text NOT NULL,
    order_item_id bigint NOT NULL,
    product_id bigint NOT NULL,
    serial_number text DEFAULT '',
    quantity numeric(18,6) NOT NULL DEFAULT 1,
    customer_id bigint,
    customer_name text DEFAULT '',
    customer_phone text DEFAULT '',
    start_date timestamptz NOT NULL,
    end_date timestamptz NOT NULL,
    duration_days bigint NOT NULL,
    type text DEFAULT '',
    provider text DEFAULT '',
    terms text DEFAULT '',
    status text NOT NULL DEFAULT 'active'
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_warranties_warranty_number ON public.warranties (warranty_number);
CREATE INDEX IF NOT EXISTS idx_warranties_order_id ON public.warranties (order_id);
CREATE INDEX IF NOT EXISTS idx_warranties_order_number ON public.warranties (order_number);
CREATE INDEX IF NOT EXISTS idx_warranties_order_item_id ON public.warranties (order_item_id);
CREATE INDEX IF NOT EXISTS idx_warranties_product_id ON public.warranties (product_id);
CREATE INDEX IF NOT EXISTS idx_warranties_serial_number ON public.warranties (serial_number);
CREATE INDEX IF NOT EXISTS idx_warranties_customer_id ON public.warranties (customer_id);
CREATE INDEX IF NOT EXISTS idx_warranties_customer_phone ON public.warranties (customer_phone);
CREATE INDEX IF NOT EXISTS idx_warranties_end_date ON public.warranties (end_date);
CREATE INDEX IF NOT EXISTS idx_warranties_status ON public.warranties (status);
CREATE INDEX IF NOT EXISTS idx_warranties_deleted_at ON public.warranties (deleted_at);

CREATE TABLE IF NOT EXISTS public.warranty_claims (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    claim_number text NOT NULL,
    warranty_id bigint NOT NULL,
    product_id bigint NOT NULL,
    serial_number text DEFAULT '',
    status text NOT NULL DEFAULT 'received',
    issue_description text NOT NULL,
    diagnosis text DEFAULT '',
    resolution text DEFAULT '',
    vendor_supplier_id bigint,
    vendor_reference text DEFAULT '',
    vendor_sent_at timestamptz,
    replacement_batch_id bigint,
    replacement_serial text DEFAULT '',
    replacement_cost numeric(19,4) NOT NULL DEFAULT 0,
    repair_cost numeric(19,4) NOT NULL DEFAULT 0,
    charge_to_vendor boolean NOT NULL DEFAULT false,
    journal_entry_id bigint,
    received_by bigint,
    handed_over_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_warranty_claims_claim_number ON public.warranty_claims (claim_number);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_warranty_id ON public.warranty_claims (warranty_id);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_product_id ON public.warranty_claims (product_id);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_serial_number ON public.warranty_claims (serial_number);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_status ON public.warranty_claims (status);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_vendor_supplier_id ON public.warranty_claims (vendor_supplier_id);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_replacement_batch_id ON public.warranty_claims (replacement_batch_id);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_journal_entry_id ON public.warranty_claims (journal_entry_id);
CREATE INDEX IF NOT EXISTS idx_warranty_claims_deleted_at ON public.warranty_claims (deleted_at);

CREATE TABLE IF NOT EXISTS public.warranty_claim_events (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    claim_id bigint NOT NULL REFERENCES public.warranty_claims(id) ON DELETE CASCADE,
    from_status text DEFAULT '',
    to_status text NOT NULL,
    note text DEFAULT '',
    user_id bigint
);
CREATE INDEX IF NOT EXISTS idx_warranty_claim_events_claim_id ON public.warranty_claim_events (claim_id);
CREATE INDEX IF NOT EXISTS idx_warranty_claim_events_deleted_at ON public.warranty_claim_events (deleted_at);
