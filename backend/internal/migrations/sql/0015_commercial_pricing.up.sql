CREATE TABLE IF NOT EXISTS public.price_books (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  code text NOT NULL CONSTRAINT uni_price_books_code UNIQUE,
  name text NOT NULL,
  description text,
  currency char(3) NOT NULL DEFAULT 'USD',
  priority integer NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true,
  valid_from timestamptz,
  valid_to timestamptz,
  created_by bigint NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_price_books_deleted_at ON public.price_books (deleted_at);
CREATE INDEX IF NOT EXISTS idx_price_books_active_priority ON public.price_books (is_active, priority DESC);

CREATE TABLE IF NOT EXISTS public.price_rules (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  price_book_id bigint NOT NULL,
  product_id bigint,
  category_id bigint,
  sub_category_id bigint,
  unit_id bigint,
  min_quantity numeric(14,4) NOT NULL DEFAULT 1,
  max_quantity numeric(14,4),
  price numeric(14,4) NOT NULL,
  priority integer NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true,
  valid_from timestamptz,
  valid_to timestamptz,
  created_by bigint NOT NULL DEFAULT 0,
  CONSTRAINT fk_price_rules_book FOREIGN KEY (price_book_id) REFERENCES public.price_books(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_price_rules_book ON public.price_rules (price_book_id);
CREATE INDEX IF NOT EXISTS idx_price_rules_target ON public.price_rules (product_id, sub_category_id, category_id);
CREATE INDEX IF NOT EXISTS idx_price_rules_tier ON public.price_rules (min_quantity, max_quantity);

CREATE TABLE IF NOT EXISTS public.customer_price_books (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  customer_id bigint NOT NULL,
  price_book_id bigint NOT NULL,
  priority integer NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true,
  valid_from timestamptz,
  valid_to timestamptz,
  created_by bigint NOT NULL DEFAULT 0,
  CONSTRAINT fk_customer_price_books_customer FOREIGN KEY (customer_id) REFERENCES public.users(id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_price_books_book FOREIGN KEY (price_book_id) REFERENCES public.price_books(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_customer_price_books_customer ON public.customer_price_books (customer_id, is_active);

CREATE TABLE IF NOT EXISTS public.customer_prices (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  customer_id bigint NOT NULL,
  product_id bigint NOT NULL,
  unit_id bigint,
  min_quantity numeric(14,4) NOT NULL DEFAULT 1,
  max_quantity numeric(14,4),
  price numeric(14,4) NOT NULL,
  priority integer NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true,
  valid_from timestamptz,
  valid_to timestamptz,
  created_by bigint NOT NULL DEFAULT 0,
  CONSTRAINT fk_customer_prices_customer FOREIGN KEY (customer_id) REFERENCES public.users(id) ON DELETE CASCADE,
  CONSTRAINT fk_customer_prices_product FOREIGN KEY (product_id) REFERENCES public.products(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_customer_prices_lookup ON public.customer_prices (customer_id, product_id, is_active);

ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS catalog_unit_price numeric(14,4) NOT NULL DEFAULT 0;
ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS price_source text NOT NULL DEFAULT 'catalog';
ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS price_book_id bigint;
ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS price_rule_id bigint;
ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS customer_price_id bigint;
CREATE INDEX IF NOT EXISTS idx_order_items_price_source ON public.order_items (price_source);

INSERT INTO public.permissions (name, "group", description, created_at, updated_at)
VALUES
  ('pricing.read', 'Pricing', 'View price books and commercial prices', NOW(), NOW()),
  ('pricing.write', 'Pricing', 'Manage price books and customer pricing', NOW(), NOW())
ON CONFLICT (name) DO NOTHING;

INSERT INTO public.role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM public.roles r
CROSS JOIN public.permissions p
WHERE r.name IN ('Admin', 'Manager')
  AND p.name IN ('pricing.read', 'pricing.write')
ON CONFLICT DO NOTHING;
