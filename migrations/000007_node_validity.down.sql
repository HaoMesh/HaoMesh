-- Reverts the node validity columns and index.
DROP INDEX IF EXISTS nodes_validity_backoff_idx;
ALTER TABLE nodes DROP CONSTRAINT IF EXISTS nodes_validity_state_check;
ALTER TABLE nodes
    DROP COLUMN IF EXISTS validity_backoff_until,
    DROP COLUMN IF EXISTS validity_checked_at,
    DROP COLUMN IF EXISTS validity_fail_count,
    DROP COLUMN IF EXISTS validity_state;
