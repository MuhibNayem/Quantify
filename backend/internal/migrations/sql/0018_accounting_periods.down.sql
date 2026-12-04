DELETE FROM public.role_permissions rp
USING public.roles r, public.permissions p
WHERE rp.role_id = r.id
  AND rp.permission_id = p.id
  AND r.name IN ('Admin', 'Manager')
  AND p.name = 'finance.manage';
DELETE FROM public.permissions WHERE name = 'finance.manage';
DROP TABLE IF EXISTS public.accounting_periods;
