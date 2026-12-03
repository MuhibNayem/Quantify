-- 0023_p1_complete_fis.down.sql

DELETE FROM public.role_permissions
WHERE permission_id IN (
  SELECT id FROM public.permissions WHERE name IN ('expenses.read', 'expenses.write', 'tax.manage')
);

DELETE FROM public.permissions
WHERE name IN ('expenses.read', 'expenses.write', 'tax.manage');

ALTER TABLE public.purchase_orders
  DROP COLUMN IF EXISTS landed_cost_amount,
  DROP COLUMN IF EXISTS input_vat_amount;

DROP TABLE IF EXISTS public.customer_advance_applications;

ALTER TABLE public.returns
  DROP COLUMN IF EXISTS advance_credit;

ALTER TABLE public.accounts_receivables
  DROP COLUMN IF EXISTS write_off_journal_entry_id,
  DROP COLUMN IF EXISTS write_off_reason,
  DROP COLUMN IF EXISTS written_off_amount;

ALTER TABLE public.cash_drawer_sessions
  DROP COLUMN IF EXISTS close_journal_entry_id;

ALTER TABLE public.cash_drops
  DROP COLUMN IF EXISTS journal_entry_id;

ALTER TABLE public.order_items
  DROP COLUMN IF EXISTS tax_inclusive,
  DROP COLUMN IF EXISTS tax_amount,
  DROP COLUMN IF EXISTS tax_rate,
  DROP COLUMN IF EXISTS tax_class_id;

DROP INDEX IF EXISTS idx_products_tax_class_id;
ALTER TABLE public.products
  DROP COLUMN IF EXISTS tax_class_id;

DROP TABLE IF EXISTS public.tax_classes;

DROP TABLE IF EXISTS public.order_payments;

DROP TABLE IF EXISTS public.expenses;

DROP INDEX IF EXISTS idx_journal_entries_reversed_entry_id;
ALTER TABLE public.journal_entries
  DROP COLUMN IF EXISTS reversed_entry_id;

DELETE FROM public.accounts
WHERE code IN (
  '1010', '1020', '1030', '1040', '1400',
  '3100', '3200', '3300',
  '5200', '5300', '5400', '5500', '5600', '5700', '5800', '5900'
) AND id NOT IN (SELECT DISTINCT account_id FROM public.journal_lines);
