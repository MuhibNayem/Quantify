-- Revert 0022_fis_uom_bargaining

DELETE FROM public.system_settings
WHERE key IN (
  'price_override_enabled',
  'price_override_require_reason',
  'price_override_max_discount_percent',
  'price_override_min_margin_percent',
  'price_override_allow_below_cost'
);

DELETE FROM public.role_permissions rp
USING public.permissions p
WHERE rp.permission_id = p.id
  AND p.name IN ('pos.price_override', 'pos.price_override_below_cost');

DELETE FROM public.permissions
WHERE name IN ('pos.price_override', 'pos.price_override_below_cost');

DROP TABLE IF EXISTS public.price_override_approvals;

ALTER TABLE public.order_items
  DROP COLUMN IF EXISTS returned_cost,
  DROP COLUMN IF EXISTS line_cost,
  DROP COLUMN IF EXISTS approved_by,
  DROP COLUMN IF EXISTS override_by,
  DROP COLUMN IF EXISTS override_reason;

ALTER TABLE public.batch_splits
  ALTER COLUMN quantity TYPE numeric(14,4);

ALTER TABLE public.stocktake_lines
  ALTER COLUMN variance TYPE numeric(14,4),
  ALTER COLUMN counted_quantity TYPE numeric(14,4),
  ALTER COLUMN system_quantity TYPE numeric(14,4);

ALTER TABLE public.stock_transfers
  ALTER COLUMN quantity TYPE numeric(14,4);

ALTER TABLE public.purchase_return_items
  ALTER COLUMN quantity TYPE numeric(14,4);

ALTER TABLE public.purchase_order_items
  ALTER COLUMN base_received_quantity TYPE numeric(14,4),
  ALTER COLUMN base_ordered_quantity TYPE numeric(14,4),
  ALTER COLUMN unit_factor TYPE numeric(14,4),
  ALTER COLUMN received_quantity TYPE numeric(14,4),
  ALTER COLUMN ordered_quantity TYPE numeric(14,4);

ALTER TABLE public.return_items
  ALTER COLUMN quantity TYPE numeric(14,4);

ALTER TABLE public.order_items
  ALTER COLUMN base_quantity TYPE numeric(14,4),
  ALTER COLUMN returned_qty TYPE numeric(14,4),
  ALTER COLUMN quantity TYPE numeric(14,4);

ALTER TABLE public.stock_adjustments
  ALTER COLUMN new_quantity TYPE numeric(14,4),
  ALTER COLUMN previous_quantity TYPE numeric(14,4),
  ALTER COLUMN quantity TYPE numeric(14,4);

ALTER TABLE public.batches
  DROP COLUMN IF EXISTS remaining_value,
  ALTER COLUMN quantity TYPE numeric(14,4);

UPDATE public.unit_dimensions
SET base_unit_id = NULL
WHERE code = 'packaging';

DELETE FROM public.units
WHERE dimension_id IN (SELECT id FROM public.unit_dimensions WHERE code = 'packaging')
  AND code IN ('pack', 'coil', 'bundle', 'roll', 'box', 'carton', 'bag', 'sack', 'crate', 'pallet');

DELETE FROM public.unit_dimensions
WHERE code = 'packaging';

ALTER TABLE public.units
  DROP COLUMN IF EXISTS is_custom;

ALTER TABLE public.supplier_payments
  DROP COLUMN IF EXISTS unapplied_amount;

ALTER TABLE public.payments
  DROP COLUMN IF EXISTS unapplied_amount;

ALTER TABLE public.accounts_payables
  DROP COLUMN IF EXISTS credited_amount;

ALTER TABLE public.accounts_receivables
  DROP COLUMN IF EXISTS credited_amount;

DELETE FROM public.accounts
WHERE code IN ('1300', '2200')
  AND id NOT IN (SELECT DISTINCT account_id FROM public.journal_lines);

DROP TRIGGER IF EXISTS trg_journal_lines_balanced ON public.journal_lines;
DROP TRIGGER IF EXISTS trg_journal_entries_balanced ON public.journal_entries;
DROP FUNCTION IF EXISTS public.verify_journal_entry_balanced();

DROP TRIGGER IF EXISTS trg_journal_lines_immutable ON public.journal_lines;
DROP TRIGGER IF EXISTS trg_journal_entries_immutable ON public.journal_entries;
DROP FUNCTION IF EXISTS public.prevent_ledger_mutation();

ALTER TABLE public.journal_lines
  DROP CONSTRAINT IF EXISTS chk_journal_lines_single_sided,
  DROP CONSTRAINT IF EXISTS chk_journal_lines_non_negative;
