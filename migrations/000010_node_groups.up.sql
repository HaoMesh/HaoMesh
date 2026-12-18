-- Manual node groups: an operator-facing organization layer that coexists
-- with tag-based routing. Tags decide how traffic is routed; groups only
-- organize the node ledger and bulk operations.
CREATE TABLE IF NOT EXISTS node_groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name        text NOT NULL,
    color       text NOT NULL DEFAULT '',
    sort_order  integer NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS node_groups_tenant_name_key
    ON node_groups (tenant_id, lower(name));

CREATE TABLE IF NOT EXISTS node_group_members (
    tenant_id  uuid NOT NULL,
    group_id   uuid NOT NULL,
    node_id    uuid NOT NULL,
    position   integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, node_id),
    FOREIGN KEY (tenant_id, group_id) REFERENCES node_groups (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, node_id) REFERENCES nodes (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS node_group_members_tenant_node_idx
    ON node_group_members (tenant_id, node_id);
