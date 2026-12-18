-- Per-share node latency cap (milliseconds). 0 means no cap; a positive
-- value only includes nodes whose maintained metric_latency_ms is known and
-- at or below the cap when the subscription is rendered.
ALTER TABLE shares
    ADD COLUMN IF NOT EXISTS max_latency_ms integer NOT NULL DEFAULT 0;

ALTER TABLE shares
    DROP CONSTRAINT IF EXISTS shares_max_latency_ms_check,
    ADD CONSTRAINT shares_max_latency_ms_check
        CHECK (max_latency_ms >= 0 AND max_latency_ms <= 600000);
