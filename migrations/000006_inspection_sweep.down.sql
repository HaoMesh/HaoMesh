-- Reverts the rolling-sweep columns and index. Existing wave jobs keep their
-- rows; only the schedule-backed sweep state disappears.
DROP INDEX IF EXISTS inspection_jobs_schedule_idx;
DROP INDEX IF EXISTS inspection_jobs_active_schedule_idx;
ALTER TABLE inspection_jobs DROP COLUMN IF EXISTS schedule_id;
ALTER TABLE inspection_schedules DROP CONSTRAINT IF EXISTS inspection_schedules_wave_size_check;
ALTER TABLE inspection_schedules
    DROP COLUMN IF EXISTS sweep_done,
    DROP COLUMN IF EXISTS wave_size,
    DROP COLUMN IF EXISTS sweep_started_at,
    DROP COLUMN IF EXISTS cursor_node_id;
