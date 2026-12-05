-- 0026_category_mappings
-- Global product-database categories (seen by barcode lookup) mapped to the
-- store's own categories and sub-categories, so scans can fill them in.

CREATE TABLE IF NOT EXISTS public.category_mappings (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    global_key varchar(300) NOT NULL,
    global_category varchar(150) NOT NULL,
    global_sub varchar(150),
    global_path text,
    category_id bigint NULL REFERENCES public.categories(id) ON DELETE SET NULL,
    sub_category_id bigint NULL REFERENCES public.sub_categories(id) ON DELETE SET NULL,
    seen_count integer NOT NULL DEFAULT 0,
    last_seen_at timestamptz,
    example_product varchar(200)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_category_mappings_global_key ON public.category_mappings (global_key);
CREATE INDEX IF NOT EXISTS idx_category_mappings_category_id ON public.category_mappings (category_id);
CREATE INDEX IF NOT EXISTS idx_category_mappings_sub_category_id ON public.category_mappings (sub_category_id);
CREATE INDEX IF NOT EXISTS idx_category_mappings_deleted_at ON public.category_mappings (deleted_at);
