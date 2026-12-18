-- Per-share device allowlist. When a share has at least one binding, only
-- requests whose derived device hash matches a row may fetch the subscription.
CREATE TABLE IF NOT EXISTS share_device_bindings (
    id          bigserial PRIMARY KEY,
    tenant_id   uuid NOT NULL,
    share_id    uuid NOT NULL,
    device_hash text NOT NULL,
    label       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, share_id, device_hash),
    FOREIGN KEY (tenant_id, share_id) REFERENCES shares (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS share_device_bindings_share_idx
    ON share_device_bindings (tenant_id, share_id, created_at DESC);