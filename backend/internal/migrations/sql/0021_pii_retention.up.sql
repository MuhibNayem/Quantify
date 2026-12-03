ALTER TABLE public.users
  ADD COLUMN IF NOT EXISTS deactivated_at timestamptz;

CREATE INDEX IF NOT EXISTS idx_users_deactivated_at
  ON public.users (deactivated_at)
  WHERE deactivated_at IS NOT NULL;

-- Existing user/customer and supplier search documents contain plaintext PII.
-- They are rebuilt with non-PII content the next time those entities change.
DELETE FROM public.global_search_entries
 WHERE entity_type IN ('user', 'supplier');
