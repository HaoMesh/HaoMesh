-- Node validity bookkeeping driven by the connectivity inspection.
--
-- validity_state: unknown → valid | blocked | unreachable
-- validity_fail_count: consecutive unreachable verdicts (reset by a valid one)
-- validity_backoff_until: next time a rolling sweep may pick this node again
--   (5 min × 2^(n-1), capped at 24h — computed in applyInspectionValidityTx)
ALTER TABLE nodes
    ADD COLUMN IF NOT EXISTS validity_state text NOT NULL DEFAULT 'unknown',
    ADD COLUMN IF NOT EXISTS validity_fail_count integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS validity_checked_at timestamp with time zone,
    ADD COLUMN IF NOT EXISTS validity_backoff_until timestamp with time zone;

ALTER TABLE nodes
    DROP CONSTRAINT IF EXISTS nodes_validity_state_check,
    ADD CONSTRAINT nodes_validity_state_check
        CHECK (validity_state IN ('unknown', 'valid', 'blocked', 'unreachable'));

CREATE INDEX IF NOT EXISTS nodes_validity_backoff_idx
    ON nodes (tenant_id, validity_backoff_until)
    WHERE validity_backoff_until IS NOT NULL;
