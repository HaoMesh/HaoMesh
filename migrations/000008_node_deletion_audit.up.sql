-- Audit trail for the bulk deletion of nodes whose connectivity inspection
-- came back completely unreachable. The full node row is kept as a JSON
-- snapshot so a deletion can be reviewed (or restored) later.
CREATE TABLE IF NOT EXISTS node_deletion_audit (
    id bigserial PRIMARY KEY,
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    job_id uuid,
    reason text NOT NULL,
    snapshot jsonb NOT NULL,
    deleted_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS node_deletion_audit_tenant_idx
    ON node_deletion_audit (tenant_id, deleted_at DESC);
CREATE INDEX IF NOT EXISTS node_deletion_audit_job_idx
    ON node_deletion_audit (job_id);
