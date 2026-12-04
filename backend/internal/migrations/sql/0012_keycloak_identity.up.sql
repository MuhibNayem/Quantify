ALTER TABLE public.users
  ADD COLUMN IF NOT EXISTS keycloak_sub text;

DROP INDEX IF EXISTS public.idx_users_email;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email
  ON public.users (email)
  WHERE email IS NOT NULL AND email <> '';

DROP INDEX IF EXISTS public.idx_users_phone_number;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone_number
  ON public.users (phone_number)
  WHERE phone_number IS NOT NULL AND phone_number <> '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_keycloak_sub
  ON public.users (keycloak_sub)
  WHERE keycloak_sub IS NOT NULL AND keycloak_sub <> '';

CREATE TABLE IF NOT EXISTS public.user_mfa (
  id bigserial PRIMARY KEY,
  created_at timestamp with time zone,
  updated_at timestamp with time zone,
  deleted_at timestamp with time zone,
  user_id bigint NOT NULL,
  secret text NOT NULL,
  enabled boolean NOT NULL DEFAULT false,
  recovery_codes text NOT NULL DEFAULT '[]',
  last_used_at timestamp with time zone
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_mfa_user_id
  ON public.user_mfa (user_id)
  WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_user_mfa_deleted_at
  ON public.user_mfa (deleted_at);
