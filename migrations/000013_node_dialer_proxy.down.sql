ALTER TABLE nodes DROP CONSTRAINT IF EXISTS nodes_dialer_proxy_tenant_fk;
ALTER TABLE nodes DROP COLUMN IF EXISTS dialer_proxy_node_id;