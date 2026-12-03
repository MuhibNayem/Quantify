-- 0022_fis_uom_bargaining
-- 1. General ledger append-only immutability triggers, line constraints, and
--    commit-time double-entry balance enforcement.
-- 2. Customer advances (2200) and vendor prepayments (1300) accounts plus
--    AR/AP subledger reconciliation columns (credited_amount, unapplied_amount).
-- 3. Packaging UOM dimension, standard packaging units, custom unit flag, and
--    6-decimal quantity precision for small units.
-- 4. Per-line POS price override auditing columns, manager approval tokens,
--    RBAC permissions, and policy settings.

-- ── 1. General Ledger Immutability & Double-Entry DB Enforcement ──────────

ALTER TABLE public.journal_lines
  DROP CONSTRAINT IF EXISTS chk_journal_lines_non_negative,
  ADD CONSTRAINT chk_journal_lines_non_negative CHECK (debit >= 0 AND credit >= 0);

ALTER TABLE public.journal_lines
  DROP CONSTRAINT IF EXISTS chk_journal_lines_single_sided,
  ADD CONSTRAINT chk_journal_lines_single_sided CHECK (
    (debit > 0 AND credit = 0) OR (credit > 0 AND debit = 0)
  );

CREATE OR REPLACE FUNCTION public.prevent_ledger_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  RAISE EXCEPTION 'general ledger table "%" is append-only; % operations are forbidden', TG_TABLE_NAME, TG_OP
    USING ERRCODE = '55000';
END;
$$;

DROP TRIGGER IF EXISTS trg_journal_entries_immutable ON public.journal_entries;
CREATE TRIGGER trg_journal_entries_immutable
  BEFORE UPDATE OR DELETE ON public.journal_entries
  FOR EACH ROW
  EXECUTE FUNCTION public.prevent_ledger_mutation();

DROP TRIGGER IF EXISTS trg_journal_lines_immutable ON public.journal_lines;
CREATE TRIGGER trg_journal_lines_immutable
  BEFORE UPDATE OR DELETE ON public.journal_lines
  FOR EACH ROW
  EXECUTE FUNCTION public.prevent_ledger_mutation();

CREATE OR REPLACE FUNCTION public.verify_journal_entry_balanced()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
  v_entry_id bigint;
  v_line_count bigint;
  v_total_debit numeric(19,4);
  v_total_credit numeric(19,4);
BEGIN
  IF TG_TABLE_NAME = 'journal_entries' THEN
    v_entry_id := NEW.id;
  ELSE
    v_entry_id := NEW.journal_entry_id;
  END IF;

  SELECT COUNT(*), COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0)
    INTO v_line_count, v_total_debit, v_total_credit
    FROM public.journal_lines
   WHERE journal_entry_id = v_entry_id
     AND deleted_at IS NULL;

  IF v_line_count < 2 THEN
    RAISE EXCEPTION 'journal entry % must have at least 2 lines (got %)', v_entry_id, v_line_count
      USING ERRCODE = '23514';
  END IF;

  IF v_total_debit <= 0 OR v_total_debit <> v_total_credit THEN
    RAISE EXCEPTION 'journal entry % is unbalanced: debits=% credits=%', v_entry_id, v_total_debit, v_total_credit
      USING ERRCODE = '23514';
  END IF;

  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_journal_entries_balanced ON public.journal_entries;
CREATE CONSTRAINT TRIGGER trg_journal_entries_balanced
  AFTER INSERT ON public.journal_entries
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW
  EXECUTE FUNCTION public.verify_journal_entry_balanced();

DROP TRIGGER IF EXISTS trg_journal_lines_balanced ON public.journal_lines;
CREATE CONSTRAINT TRIGGER trg_journal_lines_balanced
  AFTER INSERT ON public.journal_lines
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW
  EXECUTE FUNCTION public.verify_journal_entry_balanced();

-- ── 2. AR/AP Advance/Prepayment Accounts & Subledger Reconciliation ───────

INSERT INTO public.accounts (code, name, type, description, is_active, system, created_at, updated_at)
VALUES
  ('1300', 'Vendor Prepayments', 'ASSET', 'Overpayments and advance credits with suppliers', true, true, NOW(), NOW()),
  ('2200', 'Customer Advances', 'LIABILITY', 'Overpayments and advance credits owed to customers', true, true, NOW(), NOW())
ON CONFLICT (code) DO NOTHING;

ALTER TABLE public.accounts_receivables
  ADD COLUMN IF NOT EXISTS credited_amount numeric(19,4) NOT NULL DEFAULT 0;

ALTER TABLE public.accounts_payables
  ADD COLUMN IF NOT EXISTS credited_amount numeric(19,4) NOT NULL DEFAULT 0;

ALTER TABLE public.payments
  ADD COLUMN IF NOT EXISTS unapplied_amount numeric(19,4) NOT NULL DEFAULT 0;

ALTER TABLE public.supplier_payments
  ADD COLUMN IF NOT EXISTS unapplied_amount numeric(19,4) NOT NULL DEFAULT 0;

-- ── 3. Dynamic UOM Packaging Dimension, Custom Flag & Small-Unit Precision

ALTER TABLE public.units
  ADD COLUMN IF NOT EXISTS is_custom boolean NOT NULL DEFAULT false;

INSERT INTO public.unit_dimensions (code, name, created_at, updated_at)
VALUES ('packaging', 'Packaging / Container', NOW(), NOW())
ON CONFLICT (code) DO NOTHING;

INSERT INTO public.units (code, name, symbol, dimension_id, factor, is_base, is_custom, created_at, updated_at)
SELECT u.code, u.name, u.symbol, d.id, 1, u.is_base, false, NOW(), NOW()
FROM (VALUES
  ('pack',   'Pack',   'pk',   true),
  ('coil',   'Coil',   'coil', false),
  ('bundle', 'Bundle', 'bdl',  false),
  ('roll',   'Roll',   'roll', false),
  ('box',    'Box',    'box',  false),
  ('carton', 'Carton', 'ctn',  false),
  ('bag',    'Bag',    'bag',  false),
  ('sack',   'Sack',   'sack', false),
  ('crate',  'Crate',  'crt',  false),
  ('pallet', 'Pallet', 'plt',  false)
) AS u(code, name, symbol, is_base)
CROSS JOIN public.unit_dimensions d
WHERE d.code = 'packaging'
ON CONFLICT (code) DO NOTHING;

UPDATE public.unit_dimensions d
SET base_unit_id = u.id
FROM public.units u
WHERE d.code = 'packaging'
  AND u.code = 'pack'
  AND d.base_unit_id IS NULL;

-- Expand quantity/factor precision to 6 decimal places across all stock, order,
-- return, PO, transfer, stocktake, and split tables so micro-units (cm, mm, g, mg)
-- never silently round to zero in PostgreSQL.
ALTER TABLE public.batches
  ALTER COLUMN quantity TYPE numeric(18,6),
  ADD COLUMN IF NOT EXISTS remaining_value numeric(19,4);

UPDATE public.batches
SET remaining_value = ROUND(quantity * unit_cost, 4)
WHERE remaining_value IS NULL
  AND quantity > 0
  AND unit_cost > 0;

ALTER TABLE public.stock_adjustments
  ALTER COLUMN quantity TYPE numeric(18,6),
  ALTER COLUMN previous_quantity TYPE numeric(18,6),
  ALTER COLUMN new_quantity TYPE numeric(18,6);

ALTER TABLE public.order_items
  ALTER COLUMN quantity TYPE numeric(18,6),
  ALTER COLUMN returned_qty TYPE numeric(18,6),
  ALTER COLUMN base_quantity TYPE numeric(18,6);

ALTER TABLE public.return_items
  ALTER COLUMN quantity TYPE numeric(18,6);

ALTER TABLE public.purchase_order_items
  ALTER COLUMN ordered_quantity TYPE numeric(18,6),
  ALTER COLUMN received_quantity TYPE numeric(18,6),
  ALTER COLUMN unit_factor TYPE numeric(18,6),
  ALTER COLUMN base_ordered_quantity TYPE numeric(18,6),
  ALTER COLUMN base_received_quantity TYPE numeric(18,6);

ALTER TABLE public.purchase_return_items
  ALTER COLUMN quantity TYPE numeric(18,6);

ALTER TABLE public.stock_transfers
  ALTER COLUMN quantity TYPE numeric(18,6);

ALTER TABLE public.stocktake_lines
  ALTER COLUMN system_quantity TYPE numeric(18,6),
  ALTER COLUMN counted_quantity TYPE numeric(18,6),
  ALTER COLUMN variance TYPE numeric(18,6);

ALTER TABLE public.batch_splits
  ALTER COLUMN quantity TYPE numeric(18,6);

-- ── 4. Per-Line Bargaining / Price Override Audit & Manager Approvals ─────

ALTER TABLE public.order_items
  ADD COLUMN IF NOT EXISTS override_reason text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS override_by bigint,
  ADD COLUMN IF NOT EXISTS approved_by bigint,
  ADD COLUMN IF NOT EXISTS line_cost numeric(19,4),
  ADD COLUMN IF NOT EXISTS returned_cost numeric(19,4) NOT NULL DEFAULT 0;

UPDATE public.order_items
SET line_cost = ROUND(COALESCE(NULLIF(base_quantity, 0), quantity) * unit_cost, 4)
WHERE line_cost IS NULL
  AND unit_cost > 0;

CREATE TABLE IF NOT EXISTS public.price_override_approvals (
  id bigserial PRIMARY KEY,
  created_at timestamp with time zone,
  updated_at timestamp with time zone,
  deleted_at timestamp with time zone,
  code text NOT NULL,
  product_id bigint NOT NULL REFERENCES public.products(id) ON DELETE CASCADE,
  unit_id bigint REFERENCES public.units(id) ON DELETE SET NULL,
  customer_id bigint REFERENCES public.users(id) ON DELETE SET NULL,
  approved_unit_price numeric(14,4) NOT NULL,
  reason text NOT NULL DEFAULT '',
  approver_id bigint NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
  expires_at timestamp with time zone NOT NULL,
  used_at timestamp with time zone,
  used_by_order_id bigint REFERENCES public.orders(id) ON DELETE SET NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_price_override_approvals_code ON public.price_override_approvals (code);
CREATE INDEX IF NOT EXISTS idx_price_override_approvals_deleted_at ON public.price_override_approvals (deleted_at);
CREATE INDEX IF NOT EXISTS idx_price_override_approvals_product_id ON public.price_override_approvals (product_id);

-- RBAC permissions for per-line price negotiation and below-cost/floor overrides.
INSERT INTO public.permissions (name, "group", description, created_at, updated_at)
VALUES
  ('pos.price_override', 'POS', 'Override unit price on individual POS cart lines within policy guardrails', NOW(), NOW()),
  ('pos.price_override_below_cost', 'POS', 'Approve or apply POS line price overrides below cost or margin floor', NOW(), NOW())
ON CONFLICT DO NOTHING;

INSERT INTO public.role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM public.roles r
CROSS JOIN public.permissions p
WHERE r.name IN ('Admin', 'Manager')
  AND p.name IN ('pos.price_override', 'pos.price_override_below_cost')
ON CONFLICT DO NOTHING;

-- Policy settings for per-line bargaining guardrails.
INSERT INTO public.system_settings (key, value, "group", type, description, created_at, updated_at)
VALUES
  ('price_override_enabled', 'true', 'Policy', 'boolean', 'Allow authorized staff to negotiate custom per-line prices at POS', NOW(), NOW()),
  ('price_override_require_reason', 'true', 'Policy', 'boolean', 'Require a reason when overriding a line item price at POS', NOW(), NOW()),
  ('price_override_max_discount_percent', '25', 'Policy', 'number', 'Maximum percent below catalog price a cashier may negotiate without manager approval', NOW(), NOW()),
  ('price_override_min_margin_percent', '0', 'Policy', 'number', 'Minimum gross margin percent above cost required without manager approval', NOW(), NOW()),
  ('price_override_allow_below_cost', 'false', 'Policy', 'boolean', 'Allow managers with below-cost permission to approve sales below landed batch cost', NOW(), NOW())
ON CONFLICT DO NOTHING;

UPDATE public.system_settings
SET description = 'Maximum fixed-amount discount (0 = capped by manual_discount_max_percent)'
WHERE key = 'manual_discount_max_amount';
