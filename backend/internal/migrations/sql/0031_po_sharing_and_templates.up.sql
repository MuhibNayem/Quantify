-- 0031_po_sharing_and_templates.up.sql
-- Adds public shareable supplier PO portal fields on purchase_orders
-- and introduces maintainable email & invoice document templates.

ALTER TABLE purchase_orders
    ADD COLUMN IF NOT EXISTS share_token VARCHAR(96),
    ADD COLUMN IF NOT EXISTS shared_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS sent_to_email VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS supplier_viewed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS supplier_acknowledged_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS supplier_note TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS notes TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_purchase_orders_share_token
    ON purchase_orders (share_token)
    WHERE share_token IS NOT NULL AND share_token <> '';

CREATE TABLE IF NOT EXISTS document_templates (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    kind VARCHAR(24) NOT NULL, -- 'email' | 'invoice'
    name VARCHAR(120) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    subject VARCHAR(255) NOT NULL DEFAULT '',
    body_html TEXT NOT NULL DEFAULT '',
    accent_color VARCHAR(32) NOT NULL DEFAULT '#4f46e5',
    config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    updated_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_document_templates_kind ON document_templates (kind);

INSERT INTO document_templates (code, kind, name, description, subject, body_html, accent_color, config_json)
VALUES
(
    'email_po_supplier',
    'email',
    'Purchase Order to Supplier',
    'Sent to suppliers when issuing a Purchase Order, including a secure link to view and confirm the order.',
    'Purchase Order {{po_number}} from {{business_name}}',
    '<p>Dear {{supplier_contact}},</p>
<p>Please find our purchase order <strong>{{po_number}}</strong> dated <strong>{{order_date}}</strong> for <strong>{{supplier_name}}</strong>.</p>
{{items_table}}
<p style="margin-top:16px;"><strong>Total Amount:</strong> {{total_amount}}<br/><strong>Expected Delivery:</strong> {{expected_date}}</p>
<p>{{notes}}</p>
<p style="margin:24px 0;"><a href="{{public_po_url}}" style="display:inline-block;padding:12px 22px;background:{{accent_color}};color:#ffffff;text-decoration:none;border-radius:10px;font-weight:600;">View &amp; Confirm Purchase Order</a></p>
<p style="font-size:12px;color:#64748b;">Or open this link directly: <a href="{{public_po_url}}">{{public_po_url}}</a></p>
<p>Thank you,<br/><strong>{{business_name}}</strong></p>',
    '#4f46e5',
    '{"includePublicLink":true,"showUnitPrices":true,"showNotes":true}'::jsonb
),
(
    'email_customer_invoice',
    'email',
    'Customer Sales Invoice',
    'Digital receipt and sales invoice emailed to customers after checkout or on request.',
    'Invoice {{order_number}} from {{business_name}}',
    '<p>Hello {{customer_name}},</p>
<p>Thank you for shopping with <strong>{{business_name}}</strong>. Here is a summary of your order <strong>{{order_number}}</strong> placed on {{order_date}}.</p>
{{items_table}}
<p style="margin-top:16px;"><strong>Total Paid:</strong> {{total_amount}}<br/><strong>Payment Method:</strong> {{payment_method}}</p>
<p style="font-size:13px;color:#475569;">{{footer_note}}</p>
<p>Warm regards,<br/><strong>{{business_name}}</strong></p>',
    '#0d9488',
    '{"showTax":true,"showPaymentMethod":true,"footerNote":"Thank you for your business!"}'::jsonb
),
(
    'email_low_stock',
    'email',
    'Low Stock Alert Digest',
    'Automated alert sent to store managers when items fall below reorder threshold.',
    'Action Needed: Low Stock Alert — {{business_name}}',
    '<p>Hello {{recipient_name}},</p>
<p>The following products are running low on stock and may need replenishment soon:</p>
{{items_table}}
<p style="margin-top:16px;">Sign in to <strong>{{business_name}}</strong> to review stock levels and issue supplier purchase orders in one click.</p>',
    '#d97706',
    '{"showReorderSuggestion":true}'::jsonb
),
(
    'email_daily_report',
    'email',
    'Daily Sales & Purchase Briefing',
    'End-of-day summary of store revenue, gross profit, orders, and incoming stock.',
    'Daily Briefing ({{report_date}}) — {{business_name}}',
    '<p>Hello {{recipient_name}},</p>
<p>Here is your daily commerce summary for <strong>{{business_name}}</strong> on <strong>{{report_date}}</strong>:</p>
{{summary_cards}}
<p style="margin-top:16px;">Open your Reports workspace for full drill-downs and exports.</p>',
    '#4f46e5',
    '{"includeTopProducts":true,"includePayments":true}'::jsonb
),
(
    'invoice_sales',
    'invoice',
    'Sales Invoice & Receipt Layout',
    'Controls branding, columns, tax breakdown, and footer terms for printable A4/PDF sales invoices.',
    'SALES INVOICE',
    '<p>Thank you for your business. Goods sold are covered under our standard store return and warranty policy.</p>',
    '#4f46e5',
    '{"paperSize":"A4","showLogo":true,"showSKU":true,"showTax":true,"showWarranty":true,"showSignature":false,"paymentTerms":"Due on receipt","footerNote":"Thank you for your business!"}'::jsonb
),
(
    'invoice_purchase_order',
    'invoice',
    'Supplier Purchase Order Document',
    'Controls branding, terms, delivery instructions, and signature block on shareable & printable Purchase Orders.',
    'PURCHASE ORDER',
    '<p>Please confirm receipt of this Purchase Order via the link above and notify us promptly of any backorders or pricing discrepancies.</p>',
    '#4f46e5',
    '{"paperSize":"A4","showLogo":true,"showSKU":true,"showUnitPrices":true,"showSignature":true,"paymentTerms":"Net 30","shippingInstructions":"Deliver to main receiving dock during business hours (9:00 AM – 6:00 PM).","footerNote":"Authorized Purchase Order — Quantify Commerce OS"}'::jsonb
)
ON CONFLICT (code) DO NOTHING;
