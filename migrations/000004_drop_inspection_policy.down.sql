-- Recreates the retired inspection policy table so the migration is reversible.
-- The per-tier columns are restored with their original defaults because the
-- old application version reads them.

CREATE TABLE IF NOT EXISTS inspection_policies (
    tenant_id uuid NOT NULL,
    paid_concurrency integer DEFAULT 1 NOT NULL,
    paid_interval_ms integer DEFAULT 800 NOT NULL,
    free_concurrency integer DEFAULT 8 NOT NULL,
    strict_connectivity boolean DEFAULT true NOT NULL,
    google_verify_url text DEFAULT 'https://www.google.com/generate_204'::text NOT NULL,
    payload_verify_url text DEFAULT 'https://www.cloudflare.com/cdn-cgi/trace'::text NOT NULL,
    preset_id text DEFAULT 'balanced-anti-risk'::text NOT NULL,
    source_label text DEFAULT 'beck-8/subs-check'::text NOT NULL,
    source_url text DEFAULT 'https://github.com/beck-8/subs-check'::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    concurrency integer DEFAULT 2 NOT NULL,
    node_interval_ms integer DEFAULT 0 NOT NULL,
    CONSTRAINT inspection_policies_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT inspection_policies_free_concurrency_check CHECK (((free_concurrency >= 1) AND (free_concurrency <= 64))),
    CONSTRAINT inspection_policies_paid_concurrency_check CHECK (((paid_concurrency >= 1) AND (paid_concurrency <= 8))),
    CONSTRAINT inspection_policies_paid_interval_ms_check CHECK (((paid_interval_ms >= 0) AND (paid_interval_ms <= 15000)))
);
