-- 0024_promotion_archive (down)

DROP INDEX IF EXISTS idx_promotions_archived_at;
ALTER TABLE public.promotions DROP COLUMN IF EXISTS archived_at;
