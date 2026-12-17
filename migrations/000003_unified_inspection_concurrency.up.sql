-- Replaces the anti-risk tiered concurrency (paid serialized vs free parallel)
-- with one tenant-wide concurrency limit. Every node is checked at the same
-- rate, and a batch may override the limit for its own run.
--
-- The old columns stay in place so an existing deployment keeps its rows; they
-- are no longer read by the scheduler.

ALTER TABLE inspection_policies
    ADD COLUMN IF NOT EXISTS concurrency integer NOT NULL DEFAULT 2,
    ADD COLUMN IF NOT EXISTS node_interval_ms integer NOT NULL DEFAULT 0;

ALTER TABLE inspection_policies
    DROP CONSTRAINT IF EXISTS inspection_policies_concurrency_check,
    ADD CONSTRAINT inspection_policies_concurrency_check
        CHECK (concurrency >= 1 AND concurrency <= 32),
    DROP CONSTRAINT IF EXISTS inspection_policies_node_interval_ms_check,
    ADD CONSTRAINT inspection_policies_node_interval_ms_check
        CHECK (node_interval_ms >= 0 AND node_interval_ms <= 15000);

-- A batch may carry its own concurrency so one heavy run does not force the
-- tenant default up for every other run.
ALTER TABLE inspection_jobs
    ADD COLUMN IF NOT EXISTS concurrency integer;

ALTER TABLE inspection_jobs
    DROP CONSTRAINT IF EXISTS inspection_jobs_concurrency_check,
    ADD CONSTRAINT inspection_jobs_concurrency_check
        CHECK (concurrency IS NULL OR (concurrency >= 1 AND concurrency <= 32));

-- A schedule may pin its own concurrency so a nightly full sweep can be slow
-- while an hourly sample runs fast.
ALTER TABLE inspection_schedules
    ADD COLUMN IF NOT EXISTS concurrency integer;

ALTER TABLE inspection_schedules
    DROP CONSTRAINT IF EXISTS inspection_schedules_concurrency_check,
    ADD CONSTRAINT inspection_schedules_concurrency_check
        CHECK (concurrency IS NULL OR (concurrency >= 1 AND concurrency <= 32));

COMMENT ON COLUMN inspection_schedules.concurrency IS
    'Per-schedule concurrency override; NULL uses the tenant policy.';

COMMENT ON COLUMN inspection_policies.concurrency IS
    'Tenant-wide inspection concurrency; all nodes are treated alike.';
COMMENT ON COLUMN inspection_jobs.concurrency IS
    'Per-batch concurrency override; NULL uses the tenant policy.';
