-- 0024_promotion_archive
-- Promotions can be archived: retired from the working list and from checkout,
-- but kept for history and restorable.

ALTER TABLE public.promotions ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ NULL;
CREATE INDEX IF NOT EXISTS idx_promotions_archived_at ON public.promotions (archived_at);
