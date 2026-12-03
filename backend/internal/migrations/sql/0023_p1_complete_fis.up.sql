-- 0023_p1_complete_fis
-- P1 Complete FIS:
-- 1. Tender-specific asset accounts (Safe, Bank, Card Clearing, Mobile Money),
--    Input VAT Receivable (1400), Equity lifecycle accounts (3100-3300),
--    and Shop Operating Expense accounts (5200-5900).
-- 2. Journal entry reversal link (reversed_entry_id).
-- 3. Shop Operating Expenses table.
-- 4. Split-tender OrderPayments table.
-- 5. Per-product Tax Classes (exempt, exclusive, inclusive) + OrderItem tax columns.
-- 6. Cash drawer safe-drop & closing variance GL links.
-- 7. AR bad-debt write-off, Return advance credit tracking & Customer Advance applications.
-- 8. PO Input VAT & Landed Cost columns.
-- 9. RBAC permissions (expenses.read, expenses.write, tax.manage).

-- ── 1. System Chart of Accounts Extensions ────────────────────────────────

INSERT INTO public.accounts (code, name, type, description, is_active, system, created_at, updated_at)
VALUES
  ('1010', 'Safe Cash', 'ASSET', 'Back-office safe cash transferred from registers', true, true, NOW(), NOW()),
  ('1020', 'Bank Account', 'ASSET', 'Shop bank checking/settlement account', true, true, NOW(), NOW()),
  ('1030', 'Card Clearing', 'ASSET', 'POS card terminal settlements pending bank deposit', true, true, NOW(), NOW()),
  ('1040', 'Mobile Money / bKash', 'ASSET', 'Mobile wallet settlements (bKash/Nagad/etc.)', true, true, NOW(), NOW()),
  ('1400', 'Input VAT Receivable', 'ASSET', 'Recoverable VAT/tax paid on supplier purchase orders', true, true, NOW(), NOW()),
  ('3100', 'Owner''s Drawings', 'EQUITY', 'Owner cash or goods withdrawn for personal use', true, true, NOW(), NOW()),
  ('3200', 'Opening Balance Equity', 'EQUITY', 'Offsetting equity for initial cash, bank, and stock setup', true, true, NOW(), NOW()),
  ('3300', 'Retained Earnings', 'EQUITY', 'Accumulated net income closed at fiscal year-end', true, true, NOW(), NOW()),
  ('5200', 'Cash Over/Short', 'EXPENSE', 'Cash drawer closing count variances (shortages positive, overages negative)', true, true, NOW(), NOW()),
  ('5300', 'Bad Debt Expense', 'EXPENSE', 'Uncollectible customer receivables written off', true, true, NOW(), NOW()),
  ('5400', 'Marketing & Samples', 'EXPENSE', 'Free promotional samples and giveaways', true, true, NOW(), NOW()),
  ('5500', 'Rent Expense', 'EXPENSE', 'Shop, warehouse, and stall rent', true, true, NOW(), NOW()),
  ('5600', 'Utilities Expense', 'EXPENSE', 'Electricity, water, internet, and phone bills', true, true, NOW(), NOW()),
  ('5700', 'Salaries & Wages', 'EXPENSE', 'Staff payroll and daily labor wages', true, true, NOW(), NOW()),
  ('5800', 'Transport & Delivery', 'EXPENSE', 'Local delivery, courier, and freight expenses', true, true, NOW(), NOW()),
  ('5900', 'General Shop Expenses', 'EXPENSE', 'Supplies, tea/refreshments, repairs, and petty cash expenses', true, true, NOW(), NOW())
ON CONFLICT (code) DO NOTHING;

-- ── 2. Journal Reversals ──────────────────────────────────────────────────

ALTER TABLE public.journal_entries
  ADD COLUMN IF NOT EXISTS reversed_entry_id bigint REFERENCES public.journal_entries(id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_journal_entries_reversed_entry_id
  ON public.journal_entries (reversed_entry_id)
  WHERE reversed_entry_id IS NOT NULL AND deleted_at IS NULL;

-- ── 3. Shop Operating Expenses ────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS public.expenses (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  reference text NOT NULL,
  date timestamptz NOT NULL,
  category text NOT NULL,
  account_id bigint NOT NULL REFERENCES public.accounts(id),
  payment_method text NOT NULL DEFAULT 'cash',
  amount numeric(19,4) NOT NULL CHECK (amount > 0),
  vendor_name text NOT NULL DEFAULT '',
  notes text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'POSTED',
  recorded_by bigint NOT NULL,
  journal_entry_id bigint REFERENCES public.journal_entries(id),
  reversal_journal_entry_id bigint REFERENCES public.journal_entries(id)
);

CREATE INDEX IF NOT EXISTS idx_expenses_date ON public.expenses (date);
CREATE INDEX IF NOT EXISTS idx_expenses_category ON public.expenses (category);
CREATE INDEX IF NOT EXISTS idx_expenses_status ON public.expenses (status);
CREATE INDEX IF NOT EXISTS idx_expenses_deleted_at ON public.expenses (deleted_at);

-- ── 4. Split-Tender Order Payments ────────────────────────────────────────

CREATE TABLE IF NOT EXISTS public.order_payments (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  order_id bigint NOT NULL REFERENCES public.orders(id) ON DELETE CASCADE,
  method text NOT NULL,
  amount numeric(19,4) NOT NULL CHECK (amount > 0),
  reference text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_order_payments_order_id ON public.order_payments (order_id);
CREATE INDEX IF NOT EXISTS idx_order_payments_method ON public.order_payments (method);
CREATE INDEX IF NOT EXISTS idx_order_payments_deleted_at ON public.order_payments (deleted_at);

-- ── 5. Per-Product Tax Classes & OrderItem Tax Tracking ───────────────────

CREATE TABLE IF NOT EXISTS public.tax_classes (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  code text NOT NULL,
  name text NOT NULL,
  rate numeric(8,4) NOT NULL DEFAULT 0 CHECK (rate >= 0 AND rate <= 100),
  is_inclusive boolean NOT NULL DEFAULT false,
  is_default boolean NOT NULL DEFAULT false,
  is_active boolean NOT NULL DEFAULT true
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_tax_classes_code
  ON public.tax_classes (code)
  WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_tax_classes_deleted_at ON public.tax_classes (deleted_at);

INSERT INTO public.tax_classes (code, name, rate, is_inclusive, is_default, is_active, created_at, updated_at)
VALUES
  ('EXEMPT', 'Tax Exempt (0%)', 0, false, false, true, NOW(), NOW()),
  ('STANDARD', 'Standard VAT (5%)', 5, false, true, true, NOW(), NOW()),
  ('VAT_INCLUSIVE', 'VAT Inclusive (15%)', 15, true, false, true, NOW(), NOW())
ON CONFLICT (code) WHERE deleted_at IS NULL DO NOTHING;

ALTER TABLE public.products
  ADD COLUMN IF NOT EXISTS tax_class_id bigint REFERENCES public.tax_classes(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_products_tax_class_id ON public.products (tax_class_id);

ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS tax_class_id bigint REFERENCES public.tax_classes(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS tax_rate numeric(8,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS tax_amount numeric(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS tax_inclusive boolean NOT NULL DEFAULT false;

-- ── 6. Cash Drawer GL Links ───────────────────────────────────────────────

ALTER TABLE public.cash_drops
  ADD COLUMN IF NOT EXISTS journal_entry_id bigint REFERENCES public.journal_entries(id);

ALTER TABLE public.cash_drawer_sessions
  ADD COLUMN IF NOT EXISTS close_journal_entry_id bigint REFERENCES public.journal_entries(id);

-- ── 7. AR Bad-Debt Write-Off & Customer Advance Applications ──────────────

ALTER TABLE public.accounts_receivables
  ADD COLUMN IF NOT EXISTS written_off_amount numeric(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS write_off_reason text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS write_off_journal_entry_id bigint REFERENCES public.journal_entries(id);

ALTER TABLE public.returns
  ADD COLUMN IF NOT EXISTS advance_credit numeric(19,4) NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS public.customer_advance_applications (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  customer_id bigint NOT NULL REFERENCES public.users(id),
  order_id bigint REFERENCES public.orders(id),
  accounts_receivable_id bigint REFERENCES public.accounts_receivables(id),
  amount numeric(19,4) NOT NULL CHECK (amount > 0),
  applied_by bigint NOT NULL,
  journal_entry_id bigint REFERENCES public.journal_entries(id),
  notes text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_customer_advance_apps_customer ON public.customer_advance_applications (customer_id);
CREATE INDEX IF NOT EXISTS idx_customer_advance_apps_deleted_at ON public.customer_advance_applications (deleted_at);

-- ── 8. PO Input VAT & Landed Cost ─────────────────────────────────────────

ALTER TABLE public.purchase_orders
  ADD COLUMN IF NOT EXISTS input_vat_amount numeric(19,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS landed_cost_amount numeric(19,4) NOT NULL DEFAULT 0;

-- ── 9. RBAC Permissions ───────────────────────────────────────────────────

INSERT INTO public.permissions (name, "group", description, created_at, updated_at)
VALUES
  ('expenses.read', 'Finance', 'View shop operating expenses', NOW(), NOW()),
  ('expenses.write', 'Finance', 'Record and void shop operating expenses', NOW(), NOW()),
  ('tax.manage', 'Finance', 'Create and manage product tax classes', NOW(), NOW())
ON CONFLICT (name) DO NOTHING;

INSERT INTO public.role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM public.roles r
CROSS JOIN public.permissions p
WHERE r.name IN ('Admin', 'Manager')
  AND p.name IN ('expenses.read', 'expenses.write', 'tax.manage')
ON CONFLICT DO NOTHING;

INSERT INTO public.role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM public.roles r
CROSS JOIN public.permissions p
WHERE r.name = 'Staff'
  AND p.name = 'expenses.read'
ON CONFLICT DO NOTHING;
