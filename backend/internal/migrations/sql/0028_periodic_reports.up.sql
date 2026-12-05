-- 0028_periodic_reports
-- Generated daily / weekly / monthly sales & purchase reports.

CREATE TABLE IF NOT EXISTS public.periodic_reports (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz,
    frequency varchar(10) NOT NULL,
    period_start timestamptz NOT NULL,
    period_end timestamptz NOT NULL,
    label text NOT NULL,
    data text NOT NULL,
    trigger varchar(20),
    delivered_via text,
    sent_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_periodic_report_period ON public.periodic_reports (frequency, period_start);
CREATE INDEX IF NOT EXISTS idx_periodic_reports_deleted_at ON public.periodic_reports (deleted_at);
