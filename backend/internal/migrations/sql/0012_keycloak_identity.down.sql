DROP INDEX IF EXISTS public.idx_user_mfa_deleted_at;
DROP INDEX IF EXISTS public.idx_user_mfa_user_id;
DROP TABLE IF EXISTS public.user_mfa;
DROP INDEX IF EXISTS public.idx_users_keycloak_sub;
ALTER TABLE public.users DROP COLUMN IF EXISTS keycloak_sub;

DROP INDEX IF EXISTS public.idx_users_phone_number;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone_number ON public.users (phone_number);

DROP INDEX IF EXISTS public.idx_users_email;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON public.users (email);
