CREATE TABLE IF NOT EXISTS public.accounting_periods (
  id bigserial PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz,
  name text NOT NULL,
  start_date timestamptz NOT NULL,
  end_date timestamptz NOT NULL,
  status text NOT NULL DEFAULT 'OPEN',
  notes text,
  closed_by bigint,
  closed_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_accounting_periods_dates ON public.accounting_periods (start_date, end_date);
CREATE INDEX IF NOT EXISTS idx_accounting_periods_status ON public.accounting_periods (status);
CREATE INDEX IF NOT EXISTS idx_accounting_periods_deleted_at ON public.accounting_periods (deleted_at);

INSERT INTO public.permissions (name, "group", description, created_at, updated_at)
VALUES ('finance.manage', 'Finance', 'Close/reopen accounting periods and post manual journal entries', NOW(), NOW())
ON CONFLICT (name) DO NOTHING;

INSERT INTO public.role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM public.roles r
CROSS JOIN public.permissions p
WHERE r.name IN ('Admin', 'Manager')
  AND p.name = 'finance.manage'
ON CONFLICT DO NOTHING;
