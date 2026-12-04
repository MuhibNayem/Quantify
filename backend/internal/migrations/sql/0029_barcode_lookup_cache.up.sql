-- 0029_barcode_lookup_cache
-- Permanent PostgreSQL cache for successful global barcode lookups so paid
-- commercial API tiers (EAN-Search, Barcode Lookup, Go-UPC) are never billed
-- twice for the same barcode.

CREATE TABLE IF NOT EXISTS public.barcode_lookup_caches (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    code varchar(64) NOT NULL,
    found boolean NOT NULL DEFAULT true,
    provider varchar(80),
    result_json text NOT NULL,
    hit_count bigint NOT NULL DEFAULT 1,
    last_hit_at timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_barcode_lookup_caches_code ON public.barcode_lookup_caches (code);
CREATE INDEX IF NOT EXISTS idx_barcode_lookup_caches_found ON public.barcode_lookup_caches (found);
CREATE INDEX IF NOT EXISTS idx_barcode_lookup_caches_provider ON public.barcode_lookup_caches (provider);
CREATE INDEX IF NOT EXISTS idx_barcode_lookup_caches_deleted_at ON public.barcode_lookup_caches (deleted_at);
