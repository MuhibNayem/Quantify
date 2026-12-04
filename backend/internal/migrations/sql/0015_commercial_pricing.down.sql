DROP INDEX IF EXISTS public.idx_order_items_price_source;
ALTER TABLE public.order_items DROP COLUMN IF EXISTS customer_price_id;
ALTER TABLE public.order_items DROP COLUMN IF EXISTS price_rule_id;
ALTER TABLE public.order_items DROP COLUMN IF EXISTS price_book_id;
ALTER TABLE public.order_items DROP COLUMN IF EXISTS price_source;
ALTER TABLE public.order_items DROP COLUMN IF EXISTS catalog_unit_price;

DELETE FROM public.role_permissions rp
USING public.roles r, public.permissions p
WHERE rp.role_id = r.id
  AND rp.permission_id = p.id
  AND r.name IN ('Admin', 'Manager')
  AND p.name IN ('pricing.read', 'pricing.write');
DELETE FROM public.permissions WHERE name IN ('pricing.read', 'pricing.write');

DROP TABLE IF EXISTS public.customer_prices;
DROP TABLE IF EXISTS public.customer_price_books;
DROP TABLE IF EXISTS public.price_rules;
DROP TABLE IF EXISTS public.price_books;
