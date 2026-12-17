ALTER TABLE inspection_schedules DROP CONSTRAINT IF EXISTS inspection_schedules_concurrency_check;
ALTER TABLE inspection_schedules DROP COLUMN IF EXISTS concurrency;

ALTER TABLE inspection_jobs DROP CONSTRAINT IF EXISTS inspection_jobs_concurrency_check;
ALTER TABLE inspection_jobs DROP COLUMN IF EXISTS concurrency;

ALTER TABLE inspection_policies DROP CONSTRAINT IF EXISTS inspection_policies_node_interval_ms_check;
ALTER TABLE inspection_policies DROP CONSTRAINT IF EXISTS inspection_policies_concurrency_check;
ALTER TABLE inspection_policies DROP COLUMN IF EXISTS node_interval_ms;
ALTER TABLE inspection_policies DROP COLUMN IF EXISTS concurrency;
