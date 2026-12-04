DROP INDEX IF EXISTS public.idx_users_identity_provider;

ALTER TABLE public.users DROP COLUMN IF EXISTS identity_provider;
ALTER TABLE public.users DROP COLUMN IF EXISTS last_login_at;
ALTER TABLE public.users DROP COLUMN IF EXISTS email_verified;
