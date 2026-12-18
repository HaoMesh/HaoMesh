-- Optional per-node upstream dialer ("prepend proxy"). The referenced node
-- must belong to the same tenant; deleting the upstream clears the pointer.
ALTER TABLE nodes
    ADD COLUMN IF NOT EXISTS dialer_proxy_node_id uuid;

ALTER TABLE nodes
    DROP CONSTRAINT IF EXISTS nodes_dialer_proxy_tenant_fk,
    ADD CONSTRAINT nodes_dialer_proxy_tenant_fk
        FOREIGN KEY (tenant_id, dialer_proxy_node_id)
        REFERENCES nodes (tenant_id, id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS nodes_dialer_proxy_idx
    ON nodes (tenant_id, dialer_proxy_node_id)
    WHERE dialer_proxy_node_id IS NOT NULL;