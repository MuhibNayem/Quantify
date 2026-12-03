DROP INDEX IF EXISTS public.idx_users_deactivated_at;
ALTER TABLE public.users DROP COLUMN IF EXISTS deactivated_at;
