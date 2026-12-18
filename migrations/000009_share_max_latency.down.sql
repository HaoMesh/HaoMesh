-- Drops the per-share latency cap.
ALTER TABLE shares DROP CONSTRAINT IF EXISTS shares_max_latency_ms_check;
ALTER TABLE shares DROP COLUMN IF EXISTS max_latency_ms;
