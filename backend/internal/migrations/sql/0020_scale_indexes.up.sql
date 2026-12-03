CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_products_name_trgm
  ON public.products USING gin (name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_products_sku_trgm
  ON public.products USING gin (sku gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_products_barcode_trgm
  ON public.products USING gin (barcode_upc gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_products_status_category
  ON public.products (status, category_id);

CREATE INDEX IF NOT EXISTS idx_batches_fefo
  ON public.batches (product_id, location_id, expiry_date)
  WHERE quantity > 0;
CREATE INDEX IF NOT EXISTS idx_batches_location_stock
  ON public.batches (location_id, product_id)
  WHERE quantity > 0;

CREATE INDEX IF NOT EXISTS idx_orders_user_date
  ON public.orders (user_id, order_date DESC);
CREATE INDEX IF NOT EXISTS idx_orders_customer_date
  ON public.orders (customer_id, order_date DESC);
CREATE INDEX IF NOT EXISTS idx_orders_status_date
  ON public.orders (status, order_date DESC);
CREATE INDEX IF NOT EXISTS idx_order_items_order_product
  ON public.order_items (order_id, product_id);

CREATE INDEX IF NOT EXISTS idx_stock_adjustments_product_time
  ON public.stock_adjustments (product_id, adjusted_at DESC);
CREATE INDEX IF NOT EXISTS idx_stock_adjustments_location_time
  ON public.stock_adjustments (location_id, adjusted_at DESC);
CREATE INDEX IF NOT EXISTS idx_purchase_orders_status_created
  ON public.purchase_orders (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_purchase_order_items_order
  ON public.purchase_order_items (purchase_order_id);
CREATE INDEX IF NOT EXISTS idx_returns_status_created
  ON public.returns (status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_journal_entries_date_source
  ON public.journal_entries (date, source_type);
CREATE INDEX IF NOT EXISTS idx_journal_lines_account_entry
  ON public.journal_lines (account_id, journal_entry_id);

CREATE INDEX IF NOT EXISTS idx_audit_user_time
  ON public.audit_logs (user_id, "timestamp" DESC);
CREATE INDEX IF NOT EXISTS idx_audit_action_time
  ON public.audit_logs (action, "timestamp" DESC);
CREATE INDEX IF NOT EXISTS idx_notifications_user_read_time
  ON public.notifications (user_id, is_read, triggered_at DESC);
CREATE INDEX IF NOT EXISTS idx_users_active_role
  ON public.users (is_active, role_id);
