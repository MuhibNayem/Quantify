-- 0031_po_sharing_and_templates.down.sql
DROP TABLE IF EXISTS document_templates;
DROP INDEX IF EXISTS idx_purchase_orders_share_token;

ALTER TABLE purchase_orders
    DROP COLUMN IF EXISTS notes,
    DROP COLUMN IF EXISTS supplier_note,
    DROP COLUMN IF EXISTS supplier_acknowledged_at,
    DROP COLUMN IF EXISTS supplier_viewed_at,
    DROP COLUMN IF EXISTS sent_to_email,
    DROP COLUMN IF EXISTS shared_at,
    DROP COLUMN IF EXISTS share_token;
