-- Rolling sweep for scheduled inspections.
--
-- A due schedule no longer expands its whole scope into one job: each run
-- claims the next wave of at most wave_size nodes after cursor_node_id and
-- creates a normal small inspection_job linked back to the schedule. When the
-- cursor reaches the end of the scope the sweep closes and the schedule rests
-- for one interval before the next sweep starts from the beginning.
ALTER TABLE inspection_schedules
    ADD COLUMN IF NOT EXISTS cursor_node_id uuid,
    ADD COLUMN IF NOT EXISTS sweep_started_at timestamp with time zone,
    ADD COLUMN IF NOT EXISTS wave_size integer NOT NULL DEFAULT 2000,
    ADD COLUMN IF NOT EXISTS sweep_done integer NOT NULL DEFAULT 0;

ALTER TABLE inspection_schedules
    DROP CONSTRAINT IF EXISTS inspection_schedules_wave_size_check,
    ADD CONSTRAINT inspection_schedules_wave_size_check
        CHECK (wave_size >= 100 AND wave_size <= 5000);

ALTER TABLE inspection_jobs
    ADD COLUMN IF NOT EXISTS schedule_id uuid REFERENCES inspection_schedules(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS inspection_jobs_active_schedule_idx
    ON inspection_jobs (tenant_id, schedule_id)
    WHERE schedule_id IS NOT NULL AND status IN ('queued', 'running');

CREATE INDEX IF NOT EXISTS inspection_jobs_schedule_idx
    ON inspection_jobs (tenant_id, schedule_id)
    WHERE schedule_id IS NOT NULL;
