-- Optional cron expression (5 fields, UTC) that overrides refresh_interval_sec
-- for scheduled source refreshes. Empty keeps interval+jitter scheduling.
ALTER TABLE sources ADD COLUMN IF NOT EXISTS refresh_cron text NOT NULL DEFAULT '';