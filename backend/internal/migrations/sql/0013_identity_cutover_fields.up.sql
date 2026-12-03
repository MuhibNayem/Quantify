ALTER TABLE public.users
  ADD COLUMN IF NOT EXISTS email_verified boolean NOT NULL DEFAULT false;

ALTER TABLE public.users
  ADD COLUMN IF NOT EXISTS last_login_at timestamp with time zone;

ALTER TABLE public.users
  ADD COLUMN IF NOT EXISTS identity_provider text NOT NULL DEFAULT 'keycloak';

CREATE INDEX IF NOT EXISTS idx_users_identity_provider
  ON public.users (identity_provider);
