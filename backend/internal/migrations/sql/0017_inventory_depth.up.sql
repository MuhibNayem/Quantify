CREATE TABLE IF NOT EXISTS public.stocktakes (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  reference text NOT NULL,
  location_id bigint NOT NULL,
  status text NOT NULL DEFAULT 'OPEN',
  notes text,
  created_by bigint NOT NULL DEFAULT 0,
  finalized_by bigint,
  finalized_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_stocktakes_reference ON public.stocktakes (reference);
CREATE INDEX IF NOT EXISTS idx_stocktakes_location_status ON public.stocktakes (location_id, status);
CREATE INDEX IF NOT EXISTS idx_stocktakes_deleted_at ON public.stocktakes (deleted_at);

CREATE TABLE IF NOT EXISTS public.stocktake_lines (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  stocktake_id bigint NOT NULL,
  product_id bigint NOT NULL,
  batch_id bigint,
  batch_number text,
  system_quantity numeric(14,4) NOT NULL,
  counted_quantity numeric(14,4) NOT NULL DEFAULT 0,
  counted boolean NOT NULL DEFAULT false,
  variance numeric(14,4) NOT NULL DEFAULT 0,
  unit_cost numeric(14,4) NOT NULL DEFAULT 0,
  notes text,
  CONSTRAINT fk_stocktake_lines_stocktake FOREIGN KEY (stocktake_id) REFERENCES public.stocktakes(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_stocktake_lines_stocktake ON public.stocktake_lines (stocktake_id);
CREATE INDEX IF NOT EXISTS idx_stocktake_lines_product ON public.stocktake_lines (product_id);
CREATE INDEX IF NOT EXISTS idx_stocktake_lines_batch ON public.stocktake_lines (batch_id);

CREATE TABLE IF NOT EXISTS public.batch_splits (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  source_batch_id bigint NOT NULL,
  new_batch_id bigint NOT NULL,
  quantity numeric(14,4) NOT NULL,
  reason text,
  created_by bigint NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_batch_splits_source ON public.batch_splits (source_batch_id);
CREATE INDEX IF NOT EXISTS idx_batch_splits_new ON public.batch_splits (new_batch_id);

INSERT INTO public.role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM public.roles r
CROSS JOIN public.permissions p
WHERE r.name = 'Manager'
  AND p.name IN ('inventory.read', 'inventory.write')
ON CONFLICT DO NOTHING;
