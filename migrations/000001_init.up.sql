-- NodeHub consolidated schema baseline (squashed 2026-12-12).
-- Replaces migrations 000001-000053; see docs/reports/migration-squash-2026-12-12.md.
--
-- PostgreSQL database dump
--


-- Dumped from database version 19.0
-- Dumped by pg_dump version 19.0

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: public; Type: SCHEMA; Schema: -; Owner: -
--



SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: auth_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE auth_sessions (
    id uuid NOT NULL,
    user_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    token_hash text NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone
);


--
-- Name: chain_hops; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE chain_hops (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    chain_id uuid NOT NULL,
    "position" integer NOT NULL,
    role text NOT NULL,
    selector_expression text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chain_hops_position_check CHECK (("position" >= 1)),
    CONSTRAINT chain_hops_role_check CHECK ((role = ANY (ARRAY['entry'::text, 'relay'::text, 'exit'::text]))),
    CONSTRAINT chain_hops_selector_expression_check CHECK ((btrim(selector_expression) <> ''::text))
);


--
-- Name: chain_probe_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE chain_probe_requests (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    chain_id uuid NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    test_url text NOT NULL,
    requested_at timestamp with time zone DEFAULT now() NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    latency_ms integer,
    error_code text DEFAULT ''::text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    CONSTRAINT chain_probe_requests_latency_ms_check CHECK (((latency_ms IS NULL) OR (latency_ms >= 0))),
    CONSTRAINT chain_probe_requests_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'running'::text, 'success'::text, 'failed'::text])))
);


--
-- Name: chains; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE chains (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chains_name_check CHECK ((btrim(name) <> ''::text))
);


--
-- Name: config_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE config_versions (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    resource_type text NOT NULL,
    resource_id uuid NOT NULL,
    engine text NOT NULL,
    version integer NOT NULL,
    content_ref text DEFAULT ''::text NOT NULL,
    content_ciphertext bytea NOT NULL,
    content_nonce bytea NOT NULL,
    key_version integer NOT NULL,
    checksum text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    activated_at timestamp with time zone,
    CONSTRAINT config_versions_checksum_check CHECK ((btrim(checksum) <> ''::text)),
    CONSTRAINT config_versions_engine_check CHECK ((engine = ANY (ARRAY['mihomo'::text, 'sing-box'::text]))),
    CONSTRAINT config_versions_key_version_check CHECK ((key_version > 0)),
    CONSTRAINT config_versions_resource_type_check CHECK ((resource_type = ANY (ARRAY['pool'::text, 'chain'::text, 'share'::text]))),
    CONSTRAINT config_versions_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'active'::text, 'superseded'::text, 'rolled_back'::text, 'failed'::text]))),
    CONSTRAINT config_versions_version_check CHECK ((version > 0))
);


--
-- Name: delivery_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE delivery_templates (
    tenant_id uuid NOT NULL,
    name text DEFAULT 'Global Delivery Template'::text NOT NULL,
    proxy_group_name text DEFAULT 'PROXY'::text NOT NULL,
    enable_auto_group boolean DEFAULT true NOT NULL,
    auto_group_name text DEFAULT 'AUTO'::text NOT NULL,
    url_test_url text DEFAULT 'https://www.gstatic.com/generate_204'::text NOT NULL,
    url_test_interval_sec integer DEFAULT 300 NOT NULL,
    url_test_tolerance_ms integer DEFAULT 50 NOT NULL,
    enable_fallback_group boolean DEFAULT false NOT NULL,
    include_shared_routing_rules boolean DEFAULT true NOT NULL,
    default_final_action text DEFAULT 'proxy'::text NOT NULL,
    dns_mode text DEFAULT 'fake-ip'::text NOT NULL,
    dns_nameservers text[] DEFAULT ARRAY['https://1.1.1.1/dns-query'::text, 'https://dns.google/dns-query'::text] NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    preset text DEFAULT 'standard'::text NOT NULL,
    enable_region_groups boolean DEFAULT true NOT NULL,
    anti_dns_leak boolean DEFAULT true NOT NULL,
    exclude_regex text DEFAULT '过期|剩余|流量|官网|测试|到期|套餐|expire|traffic|reset'::text NOT NULL,
    include_regex text DEFAULT ''::text NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    source_label text DEFAULT ''::text NOT NULL,
    source_url text DEFAULT ''::text NOT NULL,
    source_synced_at timestamp with time zone,
    policy_groups jsonb DEFAULT '[]'::jsonb NOT NULL,
    route_rule_set_id uuid,
    CONSTRAINT delivery_templates_default_final_action_check CHECK ((default_final_action = ANY (ARRAY['proxy'::text, 'direct'::text]))),
    CONSTRAINT delivery_templates_dns_mode_check CHECK ((dns_mode = ANY (ARRAY['fake-ip'::text, 'redir-host'::text]))),
    CONSTRAINT delivery_templates_preset_check CHECK ((preset = ANY (ARRAY['minimal'::text, 'standard'::text, 'full'::text, 'custom'::text]))),
    CONSTRAINT delivery_templates_url_test_interval_sec_check CHECK (((url_test_interval_sec >= 30) AND (url_test_interval_sec <= 86400))),
    CONSTRAINT delivery_templates_url_test_tolerance_ms_check CHECK (((url_test_tolerance_ms >= 0) AND (url_test_tolerance_ms <= 5000)))
);


--
-- Name: detection_plans; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE detection_plans (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    scope_expression text NOT NULL,
    targets jsonb NOT NULL,
    interval_sec integer DEFAULT 300 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    last_run_at timestamp with time zone,
    next_run_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT detection_plans_interval_sec_check CHECK ((interval_sec >= 300))
);


--
-- Name: detection_results; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE detection_results (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    plan_id uuid NOT NULL,
    node_id uuid NOT NULL,
    target text NOT NULL,
    status text NOT NULL,
    evidence text DEFAULT ''::text NOT NULL,
    http_status integer,
    duration_ms integer DEFAULT 0 NOT NULL,
    probed_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT detection_results_duration_ms_check CHECK ((duration_ms >= 0)),
    CONSTRAINT detection_results_status_check CHECK ((status = ANY (ARRAY['granted'::text, 'blocked'::text, 'unknown'::text])))
);


--
-- Name: detection_target_configs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE detection_target_configs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    category text NOT NULL,
    name text NOT NULL,
    endpoint text NOT NULL,
    expect_marker text DEFAULT ''::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_label text DEFAULT ''::text NOT NULL,
    source_url text DEFAULT ''::text NOT NULL,
    source_synced_at timestamp with time zone,
    tag_slug text DEFAULT ''::text NOT NULL,
    match_domains text[] DEFAULT ARRAY[]::text[] NOT NULL,
    CONSTRAINT detection_target_configs_category_check CHECK ((category = ANY (ARRAY['unlock'::text, 'region'::text, 'ip_profile'::text, 'latency'::text])))
);


--
-- Name: gateway_connection_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE gateway_connection_logs (
    tenant_id uuid NOT NULL,
    pool_id uuid NOT NULL,
    connection_id text NOT NULL,
    username text NOT NULL,
    started_at timestamp with time zone,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    ended_at timestamp with time zone,
    upload_bytes bigint DEFAULT 0 NOT NULL,
    download_bytes bigint DEFAULT 0 NOT NULL,
    CONSTRAINT gateway_connection_logs_connection_id_check CHECK ((btrim(connection_id) <> ''::text)),
    CONSTRAINT gateway_connection_logs_download_bytes_check CHECK ((download_bytes >= 0)),
    CONSTRAINT gateway_connection_logs_upload_bytes_check CHECK ((upload_bytes >= 0))
);


--
-- Name: gateway_runtime_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE gateway_runtime_events (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    resource_type text NOT NULL,
    resource_id uuid NOT NULL,
    engine text DEFAULT 'mihomo'::text NOT NULL,
    action text NOT NULL,
    status text NOT NULL,
    config_version_id uuid,
    version integer DEFAULT 0 NOT NULL,
    runtime_id text DEFAULT ''::text NOT NULL,
    message text DEFAULT ''::text NOT NULL,
    occurred_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT gateway_runtime_events_action_check CHECK ((action = ANY (ARRAY['apply'::text, 'rollback'::text, 'stop'::text]))),
    CONSTRAINT gateway_runtime_events_engine_check CHECK ((btrim(engine) <> ''::text)),
    CONSTRAINT gateway_runtime_events_resource_type_check CHECK ((resource_type = ANY (ARRAY['pool'::text, 'chain'::text, 'share'::text]))),
    CONSTRAINT gateway_runtime_events_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'stopped'::text, 'error'::text, 'stopping'::text]))),
    CONSTRAINT gateway_runtime_events_version_check CHECK ((version >= 0))
);


--
-- Name: gateway_usage_daily; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE gateway_usage_daily (
    tenant_id uuid NOT NULL,
    pool_id uuid NOT NULL,
    username text NOT NULL,
    usage_date date NOT NULL,
    upload_bytes bigint DEFAULT 0 NOT NULL,
    download_bytes bigint DEFAULT 0 NOT NULL,
    connections bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT gateway_usage_daily_connections_check CHECK ((connections >= 0)),
    CONSTRAINT gateway_usage_daily_download_bytes_check CHECK ((download_bytes >= 0)),
    CONSTRAINT gateway_usage_daily_upload_bytes_check CHECK ((upload_bytes >= 0)),
    CONSTRAINT gateway_usage_daily_username_check CHECK ((btrim(username) <> ''::text))
);


--
-- Name: host_entries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE host_entries (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    hostname text NOT NULL,
    ip inet NOT NULL,
    resolver text DEFAULT ''::text NOT NULL,
    scope text NOT NULL,
    scope_id uuid,
    enabled boolean DEFAULT true NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_label text DEFAULT ''::text NOT NULL,
    source_url text DEFAULT ''::text NOT NULL,
    source_synced_at timestamp with time zone,
    CONSTRAINT host_entries_check CHECK ((((scope = 'global'::text) AND (scope_id IS NULL)) OR ((scope = ANY (ARRAY['pool'::text, 'share'::text])) AND (scope_id IS NOT NULL)))),
    CONSTRAINT host_entries_hostname_check CHECK ((btrim(hostname) <> ''::text)),
    CONSTRAINT host_entries_scope_check CHECK ((scope = ANY (ARRAY['global'::text, 'pool'::text, 'share'::text])))
);


--
-- Name: ingest_errors; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE ingest_errors (
    id bigint NOT NULL,
    tenant_id uuid NOT NULL,
    source_id uuid NOT NULL,
    snapshot_id uuid,
    raw_entry text DEFAULT ''::text NOT NULL,
    error_code text NOT NULL,
    error_message text NOT NULL,
    occurred_at timestamp with time zone DEFAULT now() NOT NULL,
    resolved_at timestamp with time zone
);


--
-- Name: ingest_errors_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE ingest_errors ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME ingest_errors_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: inspection_job_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE inspection_job_items (
    id bigint NOT NULL,
    tenant_id uuid NOT NULL,
    job_id uuid NOT NULL,
    node_id uuid NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    inspection_id uuid,
    run_id uuid,
    error_code text,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    CONSTRAINT inspection_job_items_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'completed'::text, 'failed'::text, 'skipped'::text, 'cancelled'::text])))
);


--
-- Name: inspection_job_items_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE inspection_job_items ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME inspection_job_items_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: inspection_jobs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE inspection_jobs (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    scope_expression text DEFAULT ''::text NOT NULL,
    checks text[] NOT NULL,
    total integer NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    CONSTRAINT inspection_jobs_checks_check CHECK (((cardinality(checks) >= 1) AND (cardinality(checks) <= 10))),
    CONSTRAINT inspection_jobs_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128) AND (name !~ '[[:cntrl:]]'::text))),
    CONSTRAINT inspection_jobs_scope_expression_check CHECK ((char_length(scope_expression) <= 2000)),
    CONSTRAINT inspection_jobs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'completed'::text, 'partial'::text, 'failed'::text, 'cancelled'::text]))),
    CONSTRAINT inspection_jobs_total_check CHECK ((total >= 0))
);


--
-- Name: inspection_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE inspection_policies (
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
    CONSTRAINT inspection_policies_free_concurrency_check CHECK (((free_concurrency >= 1) AND (free_concurrency <= 64))),
    CONSTRAINT inspection_policies_paid_concurrency_check CHECK (((paid_concurrency >= 1) AND (paid_concurrency <= 8))),
    CONSTRAINT inspection_policies_paid_interval_ms_check CHECK (((paid_interval_ms >= 0) AND (paid_interval_ms <= 15000)))
);


--
-- Name: inspection_schedules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE inspection_schedules (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    scope_expression text NOT NULL,
    checks text[] NOT NULL,
    interval_sec integer NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    last_run_at timestamp with time zone,
    next_run_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inspection_schedules_checks_check CHECK (((cardinality(checks) >= 1) AND (cardinality(checks) <= 10))),
    CONSTRAINT inspection_schedules_interval_sec_check CHECK ((interval_sec >= 300)),
    CONSTRAINT inspection_schedules_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 128) AND (name !~ '[[:cntrl:]]'::text))),
    CONSTRAINT inspection_schedules_scope_expression_check CHECK ((char_length(scope_expression) <= 2000))
);


--
-- Name: node_inspection_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE node_inspection_runs (
    run_id uuid NOT NULL,
    inspection_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    checks jsonb NOT NULL,
    results jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT node_inspection_runs_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'running'::text, 'completed'::text, 'failed'::text])))
);


--
-- Name: node_inspections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE node_inspections (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    checks jsonb NOT NULL,
    results jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    run_id uuid DEFAULT gen_random_uuid() NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT node_inspections_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'running'::text, 'completed'::text, 'failed'::text])))
);


--
-- Name: node_secrets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE node_secrets (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    ciphertext bytea NOT NULL,
    nonce bytea NOT NULL,
    key_version integer NOT NULL,
    credential_fingerprint text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    rotated_at timestamp with time zone,
    CONSTRAINT node_secrets_key_version_check CHECK ((key_version > 0))
);


--
-- Name: node_tags; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE node_tags (
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    tag_id uuid NOT NULL,
    origin text NOT NULL,
    confidence numeric(4,3),
    expires_at timestamp with time zone,
    created_by uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT node_tags_origin_check CHECK ((origin = ANY (ARRAY['system'::text, 'auto'::text, 'rule'::text, 'manual'::text])))
);


--
-- Name: nodes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE nodes (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    identity_hash text NOT NULL,
    identity_version integer DEFAULT 1 NOT NULL,
    protocol text NOT NULL,
    server text NOT NULL,
    port integer NOT NULL,
    transport jsonb DEFAULT '{}'::jsonb NOT NULL,
    security jsonb DEFAULT '{}'::jsonb NOT NULL,
    mux jsonb DEFAULT '{}'::jsonb NOT NULL,
    extra jsonb DEFAULT '{}'::jsonb NOT NULL,
    display_name text DEFAULT ''::text NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    trust_class text DEFAULT 'T4'::text NOT NULL,
    tier text DEFAULT 'probation'::text NOT NULL,
    score numeric(5,2) DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    last_probe_ok boolean,
    last_probe_at timestamp with time zone,
    first_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    tier_changed_at timestamp with time zone DEFAULT now() NOT NULL,
    archived_at timestamp with time zone,
    tag_keys text[] DEFAULT '{}'::text[] NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_category text DEFAULT 'unclassified'::text NOT NULL,
    alias text,
    note text,
    sort_name text DEFAULT ''::text NOT NULL,
    last_checked_at timestamp with time zone,
    metric_probe_at timestamp with time zone,
    metric_latency_ms integer,
    metric_probe_level integer,
    metric_throughput_bps bigint,
    metric_country text,
    metric_exit_ip text,
    metric_unlock_granted integer,
    metric_unlock_rank smallint,
    metric_unlock_total integer,
    metric_fraud_score smallint,
    CONSTRAINT nodes_alias_check CHECK (((alias IS NULL) OR ((char_length(alias) <= 128) AND (alias !~ '[[:cntrl:]]'::text)))),
    CONSTRAINT nodes_display_name_len_check CHECK ((char_length(display_name) <= 200)),
    CONSTRAINT nodes_metric_unlock_rank_check CHECK (((metric_unlock_rank >= 0) AND (metric_unlock_rank <= 2))),
    CONSTRAINT nodes_note_check CHECK (((note IS NULL) OR ((char_length(note) <= 128) AND (note !~ '[[:cntrl:]]'::text)))),
    CONSTRAINT nodes_port_check CHECK (((port >= 1) AND (port <= 65535))),
    CONSTRAINT nodes_server_len_check CHECK ((char_length(server) <= 255)),
    CONSTRAINT nodes_source_category_check CHECK ((source_category = ANY (ARRAY['paid_subscription'::text, 'public_free'::text, 'wild'::text, 'unclassified'::text]))),
    CONSTRAINT nodes_tier_check CHECK ((tier = ANY (ARRAY['core'::text, 'good'::text, 'probation'::text, 'flaky'::text, 'dead'::text, 'archived'::text]))),
    CONSTRAINT nodes_trust_class_check CHECK ((trust_class = ANY (ARRAY['T0'::text, 'T1'::text, 'T2'::text, 'T3'::text, 'T4'::text]))),
    CONSTRAINT nodes_visibility_check CHECK ((visibility = ANY (ARRAY['private'::text, 'public'::text])))
);


--
-- Name: pools; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE pools (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    expression text DEFAULT ''::text NOT NULL,
    saved_query_id uuid,
    strategy text NOT NULL,
    min_trust_class text DEFAULT 'T4'::text NOT NULL,
    max_nodes integer DEFAULT 5000 NOT NULL,
    listen_addr text DEFAULT '0.0.0.0'::text NOT NULL,
    listen_port integer NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    daily_quota_bytes bigint DEFAULT 0 NOT NULL,
    rate_limit_bps bigint DEFAULT 0 NOT NULL,
    username text DEFAULT ''::text NOT NULL,
    password text DEFAULT ''::text NOT NULL,
    password_ciphertext bytea,
    password_nonce bytea,
    password_key_version integer,
    lb_strategy text DEFAULT ''::text NOT NULL,
    route_rule_set_id uuid,
    CONSTRAINT pools_daily_quota_nonneg CHECK ((daily_quota_bytes >= 0)),
    CONSTRAINT pools_lb_strategy_check CHECK ((lb_strategy = ANY (ARRAY[''::text, 'consistent-hashing'::text, 'round-robin'::text, 'sticky-sessions'::text]))),
    CONSTRAINT pools_listen_addr_check CHECK ((btrim(listen_addr) <> ''::text)),
    CONSTRAINT pools_listen_port_check CHECK (((listen_port >= 1) AND (listen_port <= 65535))),
    CONSTRAINT pools_max_nodes_check CHECK (((max_nodes >= 1) AND (max_nodes <= 20000))),
    CONSTRAINT pools_min_trust_class_check CHECK ((min_trust_class = ANY (ARRAY['T0'::text, 'T1'::text, 'T2'::text, 'T3'::text, 'T4'::text]))),
    CONSTRAINT pools_name_check CHECK ((btrim(name) <> ''::text)),
    CONSTRAINT pools_password_envelope_check CHECK ((((password_ciphertext IS NULL) AND (password_nonce IS NULL) AND (password_key_version IS NULL)) OR ((password_ciphertext IS NOT NULL) AND (password_nonce IS NOT NULL) AND (password_key_version IS NOT NULL)))),
    CONSTRAINT pools_password_key_version_check CHECK (((password_key_version IS NULL) OR (password_key_version > 0))),
    CONSTRAINT pools_rate_limit_nonneg CHECK ((rate_limit_bps >= 0)),
    CONSTRAINT pools_strategy_check CHECK ((strategy = ANY (ARRAY['select'::text, 'url-test'::text, 'fallback'::text, 'load-balance'::text])))
);


--
-- Name: COLUMN pools.password; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN pools.password IS 'Legacy plaintext custom password; sealed into password_ciphertext by SealLegacyPoolPasswords and then cleared.';


--
-- Name: probe_global_usage_daily; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_global_usage_daily (
    tenant_id uuid NOT NULL,
    day date NOT NULL,
    bytes bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT probe_global_usage_daily_bytes_check CHECK ((bytes >= 0))
);


--
-- Name: probe_results_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE probe_results_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: probe_results; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_results (
    id bigint DEFAULT nextval('probe_results_id_seq'::regclass) NOT NULL,
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    vantage_id uuid NOT NULL,
    level smallint NOT NULL,
    ok boolean NOT NULL,
    latency_ms integer,
    jitter_ms integer,
    throughput_bps bigint,
    exit_ip inet,
    country text,
    asn integer,
    ip_type text,
    error_code text,
    error_message text,
    duration_ms integer DEFAULT 0 NOT NULL,
    bytes_down bigint,
    bytes_up bigint,
    probed_at timestamp with time zone NOT NULL,
    CONSTRAINT probe_results_ip_type_check CHECK ((ip_type = ANY (ARRAY['residential'::text, 'datacenter'::text, 'mobile'::text]))),
    CONSTRAINT probe_results_level_check CHECK (((level >= 0) AND (level <= 3)))
)
PARTITION BY RANGE (probed_at);


--
-- Name: probe_results_2026_12; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_results_2026_12 (
    id bigint DEFAULT nextval('probe_results_id_seq'::regclass) CONSTRAINT probe_results_id_not_null NOT NULL,
    tenant_id uuid CONSTRAINT probe_results_tenant_id_not_null NOT NULL,
    node_id uuid CONSTRAINT probe_results_node_id_not_null NOT NULL,
    vantage_id uuid CONSTRAINT probe_results_vantage_id_not_null NOT NULL,
    level smallint CONSTRAINT probe_results_level_not_null NOT NULL,
    ok boolean CONSTRAINT probe_results_ok_not_null NOT NULL,
    latency_ms integer,
    jitter_ms integer,
    throughput_bps bigint,
    exit_ip inet,
    country text,
    asn integer,
    ip_type text,
    error_code text,
    error_message text,
    duration_ms integer DEFAULT 0 CONSTRAINT probe_results_duration_ms_not_null NOT NULL,
    bytes_down bigint,
    bytes_up bigint,
    probed_at timestamp with time zone CONSTRAINT probe_results_probed_at_not_null NOT NULL,
    CONSTRAINT probe_results_ip_type_check CHECK ((ip_type = ANY (ARRAY['residential'::text, 'datacenter'::text, 'mobile'::text]))),
    CONSTRAINT probe_results_level_check CHECK (((level >= 0) AND (level <= 3)))
);


--
-- Name: probe_results_2027_01; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_results_2027_01 (
    id bigint DEFAULT nextval('probe_results_id_seq'::regclass) CONSTRAINT probe_results_id_not_null NOT NULL,
    tenant_id uuid CONSTRAINT probe_results_tenant_id_not_null NOT NULL,
    node_id uuid CONSTRAINT probe_results_node_id_not_null NOT NULL,
    vantage_id uuid CONSTRAINT probe_results_vantage_id_not_null NOT NULL,
    level smallint CONSTRAINT probe_results_level_not_null NOT NULL,
    ok boolean CONSTRAINT probe_results_ok_not_null NOT NULL,
    latency_ms integer,
    jitter_ms integer,
    throughput_bps bigint,
    exit_ip inet,
    country text,
    asn integer,
    ip_type text,
    error_code text,
    error_message text,
    duration_ms integer DEFAULT 0 CONSTRAINT probe_results_duration_ms_not_null NOT NULL,
    bytes_down bigint,
    bytes_up bigint,
    probed_at timestamp with time zone CONSTRAINT probe_results_probed_at_not_null NOT NULL,
    CONSTRAINT probe_results_ip_type_check CHECK ((ip_type = ANY (ARRAY['residential'::text, 'datacenter'::text, 'mobile'::text]))),
    CONSTRAINT probe_results_level_check CHECK (((level >= 0) AND (level <= 3)))
);


--
-- Name: probe_results_default; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_results_default (
    id bigint DEFAULT nextval('probe_results_id_seq'::regclass) CONSTRAINT probe_results_id_not_null NOT NULL,
    tenant_id uuid CONSTRAINT probe_results_tenant_id_not_null NOT NULL,
    node_id uuid CONSTRAINT probe_results_node_id_not_null NOT NULL,
    vantage_id uuid CONSTRAINT probe_results_vantage_id_not_null NOT NULL,
    level smallint CONSTRAINT probe_results_level_not_null NOT NULL,
    ok boolean CONSTRAINT probe_results_ok_not_null NOT NULL,
    latency_ms integer,
    jitter_ms integer,
    throughput_bps bigint,
    exit_ip inet,
    country text,
    asn integer,
    ip_type text,
    error_code text,
    error_message text,
    duration_ms integer DEFAULT 0 CONSTRAINT probe_results_duration_ms_not_null NOT NULL,
    bytes_down bigint,
    bytes_up bigint,
    probed_at timestamp with time zone CONSTRAINT probe_results_probed_at_not_null NOT NULL,
    CONSTRAINT probe_results_ip_type_check CHECK ((ip_type = ANY (ARRAY['residential'::text, 'datacenter'::text, 'mobile'::text]))),
    CONSTRAINT probe_results_level_check CHECK (((level >= 0) AND (level <= 3)))
);


--
-- Name: probe_schedule; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_schedule (
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    next_probe_at timestamp with time zone DEFAULT now() NOT NULL,
    last_probe_at timestamp with time zone,
    consecutive_failures integer DEFAULT 0 NOT NULL,
    state text DEFAULT 'pending'::text NOT NULL,
    leased_until timestamp with time zone,
    attempts integer DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT probe_schedule_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'leased'::text, 'backoff'::text])))
);


--
-- Name: probe_source_usage_daily; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE probe_source_usage_daily (
    tenant_id uuid NOT NULL,
    source_id uuid NOT NULL,
    day date NOT NULL,
    bytes bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT probe_source_usage_daily_bytes_check CHECK ((bytes >= 0))
);


CREATE TABLE route_rule_sets (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT route_rule_sets_pkey PRIMARY KEY (id),
    CONSTRAINT route_rule_sets_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT route_rule_sets_tenant_id_name_key UNIQUE (tenant_id, name),
    CONSTRAINT route_rule_sets_name_check CHECK ((btrim(name) <> ''::text))
);


--
-- Name: route_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE route_rules (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    rule_set_id uuid NOT NULL,
    name text NOT NULL,
    priority integer DEFAULT 100 NOT NULL,
    match jsonb NOT NULL,
    target_type text NOT NULL,
    target_id uuid,
    min_trust_class text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_label text DEFAULT ''::text NOT NULL,
    source_url text DEFAULT ''::text NOT NULL,
    source_synced_at timestamp with time zone,
    target_group text DEFAULT ''::text NOT NULL,
    target_node_ids uuid[] DEFAULT ARRAY[]::uuid[] NOT NULL,
    target_tag text DEFAULT ''::text NOT NULL,
    target_strategy text DEFAULT ''::text NOT NULL,
    CONSTRAINT route_rules_match_check CHECK ((jsonb_typeof(match) = 'object'::text)),
    CONSTRAINT route_rules_min_trust_class_check CHECK ((min_trust_class = ANY (ARRAY['T0'::text, 'T1'::text, 'T2'::text, 'T3'::text, 'T4'::text]))),
    CONSTRAINT route_rules_name_check CHECK ((btrim(name) <> ''::text)),
    CONSTRAINT route_rules_priority_check CHECK (((priority >= '-1000'::integer) AND (priority <= 1000))),
    CONSTRAINT route_rules_target_pairing CHECK ((((target_type = ANY (ARRAY['pool'::text, 'chain'::text])) AND (target_id IS NOT NULL) AND (target_group = ''::text) AND (cardinality(target_node_ids) = 0) AND (target_tag = ''::text)) OR ((target_type = 'group'::text) AND (target_id IS NULL) AND (btrim(target_group) <> ''::text) AND (cardinality(target_node_ids) = 0) AND (target_tag = ''::text)) OR ((target_type = 'nodes'::text) AND (target_id IS NULL) AND (target_group = ''::text) AND (cardinality(target_node_ids) > 0) AND (target_tag = ''::text)) OR ((target_type = 'tag'::text) AND (target_id IS NULL) AND (target_group = ''::text) AND (cardinality(target_node_ids) = 0) AND (btrim(target_tag) <> ''::text)) OR ((target_type = ANY (ARRAY['proxy'::text, 'direct'::text, 'reject'::text])) AND (target_id IS NULL) AND (target_group = ''::text) AND (cardinality(target_node_ids) = 0) AND (target_tag = ''::text)))),
    CONSTRAINT route_rules_target_strategy_check CHECK ((target_strategy = ANY (ARRAY[''::text, 'url-test'::text, 'sticky-sessions'::text, 'consistent-hashing'::text, 'round-robin'::text, 'fallback'::text, 'select'::text]))),
    CONSTRAINT route_rules_target_type_check CHECK ((target_type = ANY (ARRAY['pool'::text, 'chain'::text, 'proxy'::text, 'group'::text, 'nodes'::text, 'tag'::text, 'direct'::text, 'reject'::text]))),
    CONSTRAINT route_rules_version_check CHECK ((version > 0))
);


--
-- Name: runtime_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE runtime_bindings (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    resource_type text NOT NULL,
    resource_id uuid NOT NULL,
    runtime_type text DEFAULT 'mihomo'::text NOT NULL,
    runtime_id text DEFAULT ''::text NOT NULL,
    config_version_id uuid,
    desired_action text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    last_health_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT runtime_bindings_desired_action_check CHECK ((desired_action = ANY (ARRAY['apply'::text, 'rollback'::text, 'stop'::text]))),
    CONSTRAINT runtime_bindings_resource_type_check CHECK ((resource_type = ANY (ARRAY['pool'::text, 'chain'::text, 'share'::text]))),
    CONSTRAINT runtime_bindings_runtime_type_check CHECK ((btrim(runtime_type) <> ''::text)),
    CONSTRAINT runtime_bindings_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'stopped'::text, 'error'::text, 'stopping'::text])))
);


--
-- Name: saved_queries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE saved_queries (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    expression text NOT NULL,
    created_by uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: share_access_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE share_access_logs (
    id bigint NOT NULL,
    tenant_id uuid NOT NULL,
    share_id uuid NOT NULL,
    accessed_at timestamp with time zone DEFAULT now() NOT NULL,
    remote_hash text,
    status integer DEFAULT 0 NOT NULL,
    node_count integer,
    bytes bigint,
    client_kind text DEFAULT ''::text NOT NULL,
    doc_etag text DEFAULT ''::text NOT NULL,
    format text DEFAULT ''::text NOT NULL,
    node_names jsonb DEFAULT '[]'::jsonb NOT NULL
);


--
-- Name: share_access_logs_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE share_access_logs ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME share_access_logs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: shares; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE shares (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    expression text DEFAULT ''::text NOT NULL,
    saved_query_id uuid,
    format text NOT NULL,
    token_hash text NOT NULL,
    token_prefix text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone,
    revoked_at timestamp with time zone,
    last_accessed_at timestamp with time zone,
    access_count bigint DEFAULT 0 NOT NULL,
    max_nodes integer DEFAULT 5000 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    max_devices integer DEFAULT 0 NOT NULL,
    allow_paid boolean DEFAULT false NOT NULL,
    template_id uuid,
    selection_mode text DEFAULT 'dynamic'::text NOT NULL,
    selected_node_ids uuid[] DEFAULT '{}'::uuid[] NOT NULL,
    exclude_regex text DEFAULT ''::text NOT NULL,
    include_regex text DEFAULT ''::text NOT NULL,
    deduplicate boolean DEFAULT true NOT NULL,
    only_healthy boolean DEFAULT false NOT NULL,
    chain_ids uuid[] DEFAULT '{}'::uuid[] NOT NULL,
    format_templates jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT shares_access_count_check CHECK ((access_count >= 0)),
    CONSTRAINT shares_check CHECK (((saved_query_id IS NOT NULL) OR (btrim(expression) <> ''::text) OR (cardinality(selected_node_ids) > 0) OR (cardinality(chain_ids) > 0))),
    CONSTRAINT shares_format_check CHECK ((format = ANY (ARRAY['auto'::text, 'clash'::text, 'singbox'::text, 'surge'::text, 'base64'::text, 'links'::text, 'v2ray'::text]))),
    CONSTRAINT shares_max_devices_check CHECK (((max_devices >= 0) AND (max_devices <= 10000))),
    CONSTRAINT shares_max_nodes_check CHECK (((max_nodes >= 1) AND (max_nodes <= 20000))),
    CONSTRAINT shares_selection_mode_check CHECK ((selection_mode = ANY (ARRAY['manual'::text, 'dynamic'::text, 'hybrid'::text]))),
    CONSTRAINT shares_token_hash_check CHECK ((token_hash ~ '^[0-9a-f]{64}$'::text))
);


--
-- Name: sightings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE sightings (
    id bigint NOT NULL,
    tenant_id uuid NOT NULL,
    source_id uuid NOT NULL,
    node_id uuid NOT NULL,
    snapshot_id uuid,
    name_in_source text DEFAULT ''::text NOT NULL,
    raw_entry jsonb,
    raw_ref text,
    trust_class text NOT NULL,
    visibility text NOT NULL,
    active boolean DEFAULT true NOT NULL,
    first_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT sightings_trust_class_check CHECK ((trust_class = ANY (ARRAY['T0'::text, 'T1'::text, 'T2'::text, 'T3'::text, 'T4'::text]))),
    CONSTRAINT sightings_visibility_check CHECK ((visibility = ANY (ARRAY['private'::text, 'public'::text])))
);


--
-- Name: sightings_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE sightings ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME sightings_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: source_snapshots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE source_snapshots (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    source_id uuid NOT NULL,
    fetched_at timestamp with time zone DEFAULT now() NOT NULL,
    status text NOT NULL,
    http_status integer,
    etag text,
    content_type text,
    content_hash text,
    content_ref text,
    content text,
    size_bytes bigint DEFAULT 0 NOT NULL,
    entry_count integer DEFAULT 0 NOT NULL,
    error_count integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT source_snapshots_status_check CHECK ((status = ANY (ARRAY['success'::text, 'fetch_error'::text, 'parse_error'::text, 'not_modified'::text])))
);


--
-- Name: sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE sources (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    url text,
    visibility text NOT NULL,
    trust_class text NOT NULL,
    refresh_interval_sec integer DEFAULT 3600 NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    etag text,
    last_modified text,
    last_fetch_at timestamp with time zone,
    last_success_at timestamp with time zone,
    last_error text,
    consecutive_failures integer DEFAULT 0 NOT NULL,
    quota_bytes bigint,
    expires_at timestamp with time zone,
    no_speedtest boolean DEFAULT false NOT NULL,
    probe_traffic_budget_bytes bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    archived_at timestamp with time zone,
    category text DEFAULT 'unclassified'::text NOT NULL,
    name_prefix text DEFAULT ''::text NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    headers jsonb DEFAULT '{}'::jsonb NOT NULL,
    schedule_enabled boolean DEFAULT true NOT NULL,
    name_filter text DEFAULT ''::text NOT NULL,
    name_exclude text DEFAULT ''::text NOT NULL,
    protocol_allow text[] DEFAULT '{}'::text[] NOT NULL,
    protocol_deny text[] DEFAULT '{}'::text[] NOT NULL,
    logo text DEFAULT ''::text NOT NULL,
    group_name text DEFAULT ''::text NOT NULL,
    parse_usage boolean DEFAULT true NOT NULL,
    insecure_tls boolean DEFAULT false NOT NULL,
    recheck_after_refresh boolean DEFAULT false NOT NULL,
    auto_country boolean DEFAULT false NOT NULL,
    name_replacements jsonb DEFAULT '[]'::jsonb NOT NULL,
    unique_names boolean DEFAULT false NOT NULL,
    proxy_node_id uuid,
    used_bytes bigint,
    CONSTRAINT sources_category_check CHECK ((category = ANY (ARRAY['paid_subscription'::text, 'public_free'::text, 'wild'::text, 'unclassified'::text]))),
    CONSTRAINT sources_kind_check CHECK ((kind = ANY (ARRAY['subscription_url'::text, 'file'::text, 'api'::text, 'manual'::text]))),
    CONSTRAINT sources_trust_class_check CHECK ((trust_class = ANY (ARRAY['T0'::text, 'T1'::text, 'T2'::text, 'T3'::text, 'T4'::text]))),
    CONSTRAINT sources_visibility_check CHECK ((visibility = ANY (ARRAY['private'::text, 'public'::text])))
);


--
-- Name: tag_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE tag_rules (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    condition text NOT NULL,
    actions jsonb NOT NULL,
    priority integer DEFAULT 100 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tag_rules_condition_check CHECK ((btrim(condition) <> ''::text)),
    CONSTRAINT tag_rules_name_check CHECK ((btrim(name) <> ''::text))
);


--
-- Name: tags; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE tags (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    namespace text NOT NULL,
    value text NOT NULL,
    color text DEFAULT ''::text NOT NULL,
    system boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: tenant_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE tenant_members (
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role text DEFAULT 'member'::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tenant_members_role_check CHECK ((role = ANY (ARRAY['owner'::text, 'admin'::text, 'member'::text, 'viewer'::text]))),
    CONSTRAINT tenant_members_status_check CHECK ((status = ANY (ARRAY['active'::text, 'invited'::text, 'disabled'::text])))
);


--
-- Name: tenants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE tenants (
    id uuid NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tenants_slug_check CHECK ((slug = lower(slug))),
    CONSTRAINT tenants_status_check CHECK ((status = ANY (ARRAY['active'::text, 'suspended'::text])))
);


--
-- Name: tier_transitions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE tier_transitions (
    id bigint NOT NULL,
    tenant_id uuid NOT NULL,
    node_id uuid NOT NULL,
    from_tier text NOT NULL,
    to_tier text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    window_start timestamp with time zone,
    window_end timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tier_transitions_from_tier_check CHECK ((from_tier = ANY (ARRAY['core'::text, 'good'::text, 'probation'::text, 'flaky'::text, 'dead'::text, 'archived'::text]))),
    CONSTRAINT tier_transitions_to_tier_check CHECK ((to_tier = ANY (ARRAY['core'::text, 'good'::text, 'probation'::text, 'flaky'::text, 'dead'::text, 'archived'::text])))
);


--
-- Name: tier_transitions_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE tier_transitions ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME tier_transitions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE users (
    id uuid NOT NULL,
    email text NOT NULL,
    display_name text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    password_hash text NOT NULL,
    last_login_at timestamp with time zone,
    CONSTRAINT users_email_check CHECK ((email = lower(email))),
    CONSTRAINT users_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);


--
-- Name: vantages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE vantages (
    id uuid NOT NULL,
    name text NOT NULL,
    scope text NOT NULL,
    tenant_id uuid,
    network text NOT NULL,
    region text,
    capabilities jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'online'::text NOT NULL,
    last_heartbeat_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT vantages_check CHECK ((((scope = 'platform'::text) AND (tenant_id IS NULL)) OR ((scope = 'tenant'::text) AND (tenant_id IS NOT NULL)))),
    CONSTRAINT vantages_scope_check CHECK ((scope = ANY (ARRAY['platform'::text, 'tenant'::text]))),
    CONSTRAINT vantages_status_check CHECK ((status = ANY (ARRAY['online'::text, 'offline'::text, 'degraded'::text])))
);


--
-- Name: probe_results_2026_12; Type: TABLE ATTACH; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results ATTACH PARTITION probe_results_2026_12 FOR VALUES FROM ('2026-12-01 08:00:00+08') TO ('2027-01-01 08:00:00+08');


--
-- Name: probe_results_2027_01; Type: TABLE ATTACH; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results ATTACH PARTITION probe_results_2027_01 FOR VALUES FROM ('2027-01-01 08:00:00+08') TO ('2027-02-01 08:00:00+08');


--
-- Name: probe_results_default; Type: TABLE ATTACH; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results ATTACH PARTITION probe_results_default DEFAULT;


--
-- Name: auth_sessions auth_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY auth_sessions
    ADD CONSTRAINT auth_sessions_pkey PRIMARY KEY (id);


--
-- Name: auth_sessions auth_sessions_token_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY auth_sessions
    ADD CONSTRAINT auth_sessions_token_hash_key UNIQUE (token_hash);


--
-- Name: chain_hops chain_hops_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chain_hops
    ADD CONSTRAINT chain_hops_pkey PRIMARY KEY (id);


--
-- Name: chain_hops chain_hops_tenant_id_chain_id_position_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chain_hops
    ADD CONSTRAINT chain_hops_tenant_id_chain_id_position_key UNIQUE (tenant_id, chain_id, "position");


--
-- Name: chain_probe_requests chain_probe_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chain_probe_requests
    ADD CONSTRAINT chain_probe_requests_pkey PRIMARY KEY (id);


--
-- Name: chains chains_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chains
    ADD CONSTRAINT chains_pkey PRIMARY KEY (id);


--
-- Name: chains chains_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chains
    ADD CONSTRAINT chains_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: chains chains_tenant_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chains
    ADD CONSTRAINT chains_tenant_id_name_key UNIQUE (tenant_id, name);


--
-- Name: config_versions config_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY config_versions
    ADD CONSTRAINT config_versions_pkey PRIMARY KEY (id);


--
-- Name: config_versions config_versions_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY config_versions
    ADD CONSTRAINT config_versions_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: config_versions config_versions_tenant_id_resource_type_resource_id_engine__key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY config_versions
    ADD CONSTRAINT config_versions_tenant_id_resource_type_resource_id_engine__key UNIQUE (tenant_id, resource_type, resource_id, engine, version);


--
-- Name: delivery_templates delivery_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY delivery_templates
    ADD CONSTRAINT delivery_templates_pkey PRIMARY KEY (id);


--
-- Name: detection_plans detection_plans_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_plans
    ADD CONSTRAINT detection_plans_pkey PRIMARY KEY (id);


--
-- Name: detection_plans detection_plans_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_plans
    ADD CONSTRAINT detection_plans_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: detection_plans detection_plans_tenant_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_plans
    ADD CONSTRAINT detection_plans_tenant_id_name_key UNIQUE (tenant_id, name);


--
-- Name: detection_results detection_results_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_results
    ADD CONSTRAINT detection_results_pkey PRIMARY KEY (id);


--
-- Name: detection_target_configs detection_target_configs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_target_configs
    ADD CONSTRAINT detection_target_configs_pkey PRIMARY KEY (id);


--
-- Name: detection_target_configs detection_target_configs_tenant_id_category_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_target_configs
    ADD CONSTRAINT detection_target_configs_tenant_id_category_name_key UNIQUE (tenant_id, category, name);


--
-- Name: gateway_connection_logs gateway_connection_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_connection_logs
    ADD CONSTRAINT gateway_connection_logs_pkey PRIMARY KEY (tenant_id, pool_id, connection_id);


--
-- Name: gateway_runtime_events gateway_runtime_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_runtime_events
    ADD CONSTRAINT gateway_runtime_events_pkey PRIMARY KEY (id);


--
-- Name: gateway_usage_daily gateway_usage_daily_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_usage_daily
    ADD CONSTRAINT gateway_usage_daily_pkey PRIMARY KEY (tenant_id, pool_id, username, usage_date);


--
-- Name: host_entries host_entries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY host_entries
    ADD CONSTRAINT host_entries_pkey PRIMARY KEY (id);


--
-- Name: host_entries host_entries_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY host_entries
    ADD CONSTRAINT host_entries_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: ingest_errors ingest_errors_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY ingest_errors
    ADD CONSTRAINT ingest_errors_pkey PRIMARY KEY (id);


--
-- Name: inspection_job_items inspection_job_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_job_items
    ADD CONSTRAINT inspection_job_items_pkey PRIMARY KEY (id);


--
-- Name: inspection_job_items inspection_job_items_tenant_id_job_id_node_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_job_items
    ADD CONSTRAINT inspection_job_items_tenant_id_job_id_node_id_key UNIQUE (tenant_id, job_id, node_id);


--
-- Name: inspection_jobs inspection_jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_pkey PRIMARY KEY (id);


--
-- Name: inspection_jobs inspection_jobs_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: inspection_policies inspection_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_policies
    ADD CONSTRAINT inspection_policies_pkey PRIMARY KEY (tenant_id);


--
-- Name: inspection_schedules inspection_schedules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_schedules
    ADD CONSTRAINT inspection_schedules_pkey PRIMARY KEY (id);


--
-- Name: inspection_schedules inspection_schedules_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_schedules
    ADD CONSTRAINT inspection_schedules_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: node_inspection_runs node_inspection_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspection_runs
    ADD CONSTRAINT node_inspection_runs_pkey PRIMARY KEY (run_id);


--
-- Name: node_inspections node_inspections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspections
    ADD CONSTRAINT node_inspections_pkey PRIMARY KEY (id);


--
-- Name: node_inspections node_inspections_tenant_node_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspections
    ADD CONSTRAINT node_inspections_tenant_node_key UNIQUE (tenant_id, node_id);


--
-- Name: node_secrets node_secrets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_secrets
    ADD CONSTRAINT node_secrets_pkey PRIMARY KEY (id);


--
-- Name: node_secrets node_secrets_tenant_id_node_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_secrets
    ADD CONSTRAINT node_secrets_tenant_id_node_id_key UNIQUE (tenant_id, node_id);


--
-- Name: node_tags node_tags_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_tags
    ADD CONSTRAINT node_tags_pkey PRIMARY KEY (tenant_id, node_id, tag_id);


--
-- Name: nodes nodes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY nodes
    ADD CONSTRAINT nodes_pkey PRIMARY KEY (id);


--
-- Name: nodes nodes_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY nodes
    ADD CONSTRAINT nodes_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: nodes nodes_tenant_id_identity_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY nodes
    ADD CONSTRAINT nodes_tenant_id_identity_hash_key UNIQUE (tenant_id, identity_hash);


--
-- Name: pools pools_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY pools
    ADD CONSTRAINT pools_pkey PRIMARY KEY (id);


--
-- Name: pools pools_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY pools
    ADD CONSTRAINT pools_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: pools pools_tenant_id_listen_port_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY pools
    ADD CONSTRAINT pools_tenant_id_listen_port_key UNIQUE (tenant_id, listen_port);


--
-- Name: probe_global_usage_daily probe_global_usage_daily_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_global_usage_daily
    ADD CONSTRAINT probe_global_usage_daily_pkey PRIMARY KEY (tenant_id, day);


--
-- Name: probe_results probe_results_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results
    ADD CONSTRAINT probe_results_pkey PRIMARY KEY (id, probed_at);


--
-- Name: probe_results_2026_12 probe_results_2026_12_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results_2026_12
    ADD CONSTRAINT probe_results_2026_12_pkey PRIMARY KEY (id, probed_at);


--
-- Name: probe_results_2027_01 probe_results_2027_01_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results_2027_01
    ADD CONSTRAINT probe_results_2027_01_pkey PRIMARY KEY (id, probed_at);


--
-- Name: probe_results_default probe_results_default_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_results_default
    ADD CONSTRAINT probe_results_default_pkey PRIMARY KEY (id, probed_at);


--
-- Name: probe_schedule probe_schedule_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_schedule
    ADD CONSTRAINT probe_schedule_pkey PRIMARY KEY (tenant_id, node_id);


--
-- Name: probe_source_usage_daily probe_source_usage_daily_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_source_usage_daily
    ADD CONSTRAINT probe_source_usage_daily_pkey PRIMARY KEY (tenant_id, source_id, day);


--
-- Name: route_rules route_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY route_rules
    ADD CONSTRAINT route_rules_pkey PRIMARY KEY (id);


--
-- Name: route_rules route_rules_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY route_rules
    ADD CONSTRAINT route_rules_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: route_rules route_rules_tenant_ruleset_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY route_rules
    ADD CONSTRAINT route_rules_tenant_ruleset_name_key UNIQUE (tenant_id, rule_set_id, name);


--
-- Name: runtime_bindings runtime_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY runtime_bindings
    ADD CONSTRAINT runtime_bindings_pkey PRIMARY KEY (id);


--
-- Name: runtime_bindings runtime_bindings_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY runtime_bindings
    ADD CONSTRAINT runtime_bindings_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: runtime_bindings runtime_bindings_tenant_id_resource_type_resource_id_runtim_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY runtime_bindings
    ADD CONSTRAINT runtime_bindings_tenant_id_resource_type_resource_id_runtim_key UNIQUE (tenant_id, resource_type, resource_id, runtime_type);


--
-- Name: saved_queries saved_queries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY saved_queries
    ADD CONSTRAINT saved_queries_pkey PRIMARY KEY (id);


--
-- Name: saved_queries saved_queries_tenant_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY saved_queries
    ADD CONSTRAINT saved_queries_tenant_id_name_key UNIQUE (tenant_id, name);


--
-- Name: share_access_logs share_access_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY share_access_logs
    ADD CONSTRAINT share_access_logs_pkey PRIMARY KEY (id);


--
-- Name: shares shares_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY shares
    ADD CONSTRAINT shares_pkey PRIMARY KEY (id);


--
-- Name: shares shares_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY shares
    ADD CONSTRAINT shares_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: shares shares_token_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY shares
    ADD CONSTRAINT shares_token_hash_key UNIQUE (token_hash);


--
-- Name: sightings sightings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sightings
    ADD CONSTRAINT sightings_pkey PRIMARY KEY (id);


--
-- Name: sightings sightings_tenant_id_source_id_node_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sightings
    ADD CONSTRAINT sightings_tenant_id_source_id_node_id_key UNIQUE (tenant_id, source_id, node_id);


--
-- Name: source_snapshots source_snapshots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY source_snapshots
    ADD CONSTRAINT source_snapshots_pkey PRIMARY KEY (id);


--
-- Name: sources sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sources
    ADD CONSTRAINT sources_pkey PRIMARY KEY (id);


--
-- Name: sources sources_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sources
    ADD CONSTRAINT sources_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: tag_rules tag_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tag_rules
    ADD CONSTRAINT tag_rules_pkey PRIMARY KEY (id);


--
-- Name: tag_rules tag_rules_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tag_rules
    ADD CONSTRAINT tag_rules_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: tag_rules tag_rules_tenant_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tag_rules
    ADD CONSTRAINT tag_rules_tenant_id_name_key UNIQUE (tenant_id, name);


--
-- Name: tags tags_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tags
    ADD CONSTRAINT tags_pkey PRIMARY KEY (id);


--
-- Name: tags tags_tenant_id_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tags
    ADD CONSTRAINT tags_tenant_id_id_key UNIQUE (tenant_id, id);


--
-- Name: tags tags_tenant_id_namespace_value_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tags
    ADD CONSTRAINT tags_tenant_id_namespace_value_key UNIQUE (tenant_id, namespace, value);


--
-- Name: tenant_members tenant_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tenant_members
    ADD CONSTRAINT tenant_members_pkey PRIMARY KEY (tenant_id, user_id);


--
-- Name: tenants tenants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tenants
    ADD CONSTRAINT tenants_pkey PRIMARY KEY (id);


--
-- Name: tenants tenants_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tenants
    ADD CONSTRAINT tenants_slug_key UNIQUE (slug);


--
-- Name: tier_transitions tier_transitions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tier_transitions
    ADD CONSTRAINT tier_transitions_pkey PRIMARY KEY (id);


--
-- Name: users users_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY users
    ADD CONSTRAINT users_email_key UNIQUE (email);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: vantages vantages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY vantages
    ADD CONSTRAINT vantages_pkey PRIMARY KEY (id);


--
-- Name: auth_sessions_expires_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX auth_sessions_expires_idx ON auth_sessions USING btree (expires_at);


--
-- Name: auth_sessions_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX auth_sessions_user_idx ON auth_sessions USING btree (user_id);


--
-- Name: chain_probe_requests_chain_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chain_probe_requests_chain_idx ON chain_probe_requests USING btree (tenant_id, chain_id, requested_at DESC);


--
-- Name: chain_probe_requests_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chain_probe_requests_pending_idx ON chain_probe_requests USING btree (requested_at, id) WHERE (status = 'pending'::text);


--
-- Name: chains_tenant_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX chains_tenant_created_idx ON chains USING btree (tenant_id, created_at DESC);


--
-- Name: config_versions_one_active_uidx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX config_versions_one_active_uidx ON config_versions USING btree (tenant_id, resource_type, resource_id, engine) WHERE (status = 'active'::text);


--
-- Name: config_versions_resource_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX config_versions_resource_idx ON config_versions USING btree (tenant_id, resource_type, resource_id, engine, version DESC);


--
-- Name: delivery_templates_one_default_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX delivery_templates_one_default_idx ON delivery_templates USING btree (tenant_id) WHERE is_default;


--
-- Name: delivery_templates_tenant_name_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX delivery_templates_tenant_name_idx ON delivery_templates USING btree (tenant_id, name);


--
-- Name: detection_plans_due_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX detection_plans_due_idx ON detection_plans USING btree (next_run_at, id) WHERE (enabled = true);


--
-- Name: detection_results_node_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX detection_results_node_idx ON detection_results USING btree (tenant_id, node_id, probed_at DESC, id DESC);


--
-- Name: detection_results_plan_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX detection_results_plan_idx ON detection_results USING btree (tenant_id, plan_id, probed_at DESC, id DESC);


--
-- Name: detection_results_retain_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX detection_results_retain_idx ON detection_results USING btree (probed_at);


--
-- Name: detection_target_configs_tenant_cat_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX detection_target_configs_tenant_cat_idx ON detection_target_configs USING btree (tenant_id, category, sort_order, name);


--
-- Name: gateway_connection_logs_pool_recent_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gateway_connection_logs_pool_recent_idx ON gateway_connection_logs USING btree (tenant_id, pool_id, last_seen_at DESC);


--
-- Name: gateway_runtime_events_resource_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gateway_runtime_events_resource_idx ON gateway_runtime_events USING btree (tenant_id, resource_type, resource_id, occurred_at DESC, id DESC);


--
-- Name: gateway_runtime_events_tenant_occurred_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gateway_runtime_events_tenant_occurred_idx ON gateway_runtime_events USING btree (tenant_id, occurred_at DESC, id DESC);


--
-- Name: gateway_usage_daily_pool_date_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX gateway_usage_daily_pool_date_idx ON gateway_usage_daily USING btree (tenant_id, pool_id, usage_date);


--
-- Name: host_entries_scope_uidx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX host_entries_scope_uidx ON host_entries USING btree (tenant_id, hostname, scope, COALESCE(scope_id, '00000000-0000-0000-0000-000000000000'::uuid));


--
-- Name: host_entries_tenant_hostname_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX host_entries_tenant_hostname_idx ON host_entries USING btree (tenant_id, hostname, scope);


--
-- Name: ingest_errors_code_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ingest_errors_code_idx ON ingest_errors USING btree (tenant_id, error_code);


--
-- Name: ingest_errors_source_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ingest_errors_source_idx ON ingest_errors USING btree (tenant_id, source_id, occurred_at DESC);


--
-- Name: inspection_job_items_tenant_job_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inspection_job_items_tenant_job_id_idx ON inspection_job_items USING btree (tenant_id, job_id, id);


--
-- Name: inspection_job_items_tenant_status_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inspection_job_items_tenant_status_id_idx ON inspection_job_items USING btree (tenant_id, status, id);


--
-- Name: inspection_jobs_tenant_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inspection_jobs_tenant_created_idx ON inspection_jobs USING btree (tenant_id, created_at DESC, id DESC);


--
-- Name: inspection_schedules_due_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX inspection_schedules_due_idx ON inspection_schedules USING btree (tenant_id, enabled, next_run_at);


--
-- Name: inspection_schedules_tenant_name_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX inspection_schedules_tenant_name_key ON inspection_schedules USING btree (tenant_id, lower(name));


--
-- Name: node_inspection_runs_tenant_node_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX node_inspection_runs_tenant_node_created_idx ON node_inspection_runs USING btree (tenant_id, node_id, created_at DESC, run_id DESC);


--
-- Name: node_secrets_tenant_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX node_secrets_tenant_idx ON node_secrets USING btree (tenant_id, node_id);


--
-- Name: node_tags_tag_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX node_tags_tag_idx ON node_tags USING btree (tenant_id, tag_id, node_id);


--
-- Name: nodes_tag_keys_gin_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tag_keys_gin_idx ON nodes USING gin (tag_keys);


--
-- Name: nodes_tenant_enabled_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_enabled_id_idx ON nodes USING btree (tenant_id, enabled, id);


--
-- Name: nodes_tenant_enabled_tier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_enabled_tier_idx ON nodes USING btree (tenant_id, enabled, tier);


--
-- Name: nodes_tenant_endpoint_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_endpoint_id_idx ON nodes USING btree (tenant_id, server COLLATE "C", port, id);


--
-- Name: nodes_tenant_last_checked_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_last_checked_id_idx ON nodes USING btree (tenant_id, last_checked_at, id);


--
-- Name: nodes_tenant_last_seen_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_last_seen_id_idx ON nodes USING btree (tenant_id, last_seen_at, id);


--
-- Name: nodes_tenant_metric_country_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_metric_country_id_idx ON nodes USING btree (tenant_id, NULLIF(metric_country, ''::text) COLLATE "C", id);


--
-- Name: nodes_tenant_metric_latency_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_metric_latency_id_idx ON nodes USING btree (tenant_id, metric_latency_ms, id);


--
-- Name: nodes_tenant_metric_throughput_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_metric_throughput_id_idx ON nodes USING btree (tenant_id, metric_throughput_bps, id);


--
-- Name: nodes_tenant_metric_unlock_granted_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_metric_unlock_granted_id_idx ON nodes USING btree (tenant_id, metric_unlock_granted, id);


--
-- Name: nodes_tenant_metric_unlock_rank_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_metric_unlock_rank_id_idx ON nodes USING btree (tenant_id, metric_unlock_rank, id);


--
-- Name: nodes_tenant_protocol_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_protocol_id_idx ON nodes USING btree (tenant_id, protocol COLLATE "C", id);


--
-- Name: nodes_tenant_reachability_rank_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_reachability_rank_id_idx ON nodes USING btree (tenant_id, (
CASE
    WHEN (last_probe_ok IS TRUE) THEN 0
    WHEN (last_probe_ok IS NULL) THEN 1
    ELSE 2
END), id);


--
-- Name: nodes_tenant_score_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_score_id_idx ON nodes USING btree (tenant_id, score, id);


--
-- Name: nodes_tenant_sort_name_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_sort_name_id_idx ON nodes USING btree (tenant_id, sort_name COLLATE "C", id);


--
-- Name: nodes_tenant_source_category_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_source_category_id_idx ON nodes USING btree (tenant_id, source_category COLLATE "C", id);


--
-- Name: nodes_tenant_source_category_last_seen_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_source_category_last_seen_idx ON nodes USING btree (tenant_id, source_category, last_seen_at DESC, id DESC);


--
-- Name: nodes_tenant_tier_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_tier_idx ON nodes USING btree (tenant_id, tier);


--
-- Name: nodes_tenant_tier_rank_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_tier_rank_id_idx ON nodes USING btree (tenant_id, (
CASE tier
    WHEN 'core'::text THEN 0
    WHEN 'good'::text THEN 1
    WHEN 'probation'::text THEN 2
    WHEN 'flaky'::text THEN 3
    WHEN 'dead'::text THEN 4
    WHEN 'archived'::text THEN 5
    ELSE 6
END), id);


--
-- Name: nodes_tenant_trust_id_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_trust_id_idx ON nodes USING btree (tenant_id, trust_class COLLATE "C", id);


--
-- Name: nodes_tenant_visibility_trust_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX nodes_tenant_visibility_trust_idx ON nodes USING btree (tenant_id, visibility, trust_class);


--
-- Name: pools_tenant_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX pools_tenant_created_idx ON pools USING btree (tenant_id, created_at DESC);


--
-- Name: probe_results_node_level_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_node_level_idx ON ONLY probe_results USING btree (tenant_id, node_id, level, probed_at DESC);


--
-- Name: probe_results_2026_12_tenant_id_node_id_level_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2026_12_tenant_id_node_id_level_probed_at_idx ON probe_results_2026_12 USING btree (tenant_id, node_id, level, probed_at DESC);


--
-- Name: probe_results_node_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_node_idx ON ONLY probe_results USING btree (tenant_id, node_id, probed_at DESC);


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2026_12_tenant_id_node_id_probed_at_idx ON probe_results_2026_12 USING btree (tenant_id, node_id, probed_at DESC);


--
-- Name: probe_results_node_latency_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_node_latency_idx ON ONLY probe_results USING btree (tenant_id, node_id, probed_at DESC) WHERE (latency_ms IS NOT NULL);


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2026_12_tenant_id_node_id_probed_at_idx1 ON probe_results_2026_12 USING btree (tenant_id, node_id, probed_at DESC) WHERE (latency_ms IS NOT NULL);


--
-- Name: probe_results_node_throughput_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_node_throughput_idx ON ONLY probe_results USING btree (tenant_id, node_id, probed_at DESC) WHERE (throughput_bps IS NOT NULL);


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx2; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2026_12_tenant_id_node_id_probed_at_idx2 ON probe_results_2026_12 USING btree (tenant_id, node_id, probed_at DESC) WHERE (throughput_bps IS NOT NULL);


--
-- Name: probe_results_node_exit_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_node_exit_idx ON ONLY probe_results USING btree (tenant_id, node_id, probed_at DESC) WHERE ((country IS NOT NULL) OR (exit_ip IS NOT NULL));


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx3; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2026_12_tenant_id_node_id_probed_at_idx3 ON probe_results_2026_12 USING btree (tenant_id, node_id, probed_at DESC) WHERE ((country IS NOT NULL) OR (exit_ip IS NOT NULL));


--
-- Name: probe_results_tenant_probed_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_tenant_probed_idx ON ONLY probe_results USING btree (tenant_id, probed_at DESC);


--
-- Name: probe_results_2026_12_tenant_id_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2026_12_tenant_id_probed_at_idx ON probe_results_2026_12 USING btree (tenant_id, probed_at DESC);


--
-- Name: probe_results_2027_01_tenant_id_node_id_level_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2027_01_tenant_id_node_id_level_probed_at_idx ON probe_results_2027_01 USING btree (tenant_id, node_id, level, probed_at DESC);


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2027_01_tenant_id_node_id_probed_at_idx ON probe_results_2027_01 USING btree (tenant_id, node_id, probed_at DESC);


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2027_01_tenant_id_node_id_probed_at_idx1 ON probe_results_2027_01 USING btree (tenant_id, node_id, probed_at DESC) WHERE (latency_ms IS NOT NULL);


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx2; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2027_01_tenant_id_node_id_probed_at_idx2 ON probe_results_2027_01 USING btree (tenant_id, node_id, probed_at DESC) WHERE (throughput_bps IS NOT NULL);


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx3; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2027_01_tenant_id_node_id_probed_at_idx3 ON probe_results_2027_01 USING btree (tenant_id, node_id, probed_at DESC) WHERE ((country IS NOT NULL) OR (exit_ip IS NOT NULL));


--
-- Name: probe_results_2027_01_tenant_id_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_2027_01_tenant_id_probed_at_idx ON probe_results_2027_01 USING btree (tenant_id, probed_at DESC);


--
-- Name: probe_results_default_tenant_id_node_id_level_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_default_tenant_id_node_id_level_probed_at_idx ON probe_results_default USING btree (tenant_id, node_id, level, probed_at DESC);


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_default_tenant_id_node_id_probed_at_idx ON probe_results_default USING btree (tenant_id, node_id, probed_at DESC);


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx1; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_default_tenant_id_node_id_probed_at_idx1 ON probe_results_default USING btree (tenant_id, node_id, probed_at DESC) WHERE (latency_ms IS NOT NULL);


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx2; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_default_tenant_id_node_id_probed_at_idx2 ON probe_results_default USING btree (tenant_id, node_id, probed_at DESC) WHERE (throughput_bps IS NOT NULL);


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx3; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_default_tenant_id_node_id_probed_at_idx3 ON probe_results_default USING btree (tenant_id, node_id, probed_at DESC) WHERE ((country IS NOT NULL) OR (exit_ip IS NOT NULL));


--
-- Name: probe_results_default_tenant_id_probed_at_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_results_default_tenant_id_probed_at_idx ON probe_results_default USING btree (tenant_id, probed_at DESC);


--
-- Name: probe_schedule_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_schedule_pending_idx ON probe_schedule USING btree (next_probe_at) WHERE (state = 'pending'::text);


--
-- Name: probe_schedule_tenant_state_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX probe_schedule_tenant_state_idx ON probe_schedule USING btree (tenant_id, state, next_probe_at);


--
-- Name: route_rules_tenant_priority_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX route_rules_tenant_priority_idx ON route_rules USING btree (tenant_id, priority, id);

CREATE UNIQUE INDEX route_rule_sets_tenant_default_idx ON route_rule_sets USING btree (tenant_id) WHERE is_default;

CREATE INDEX route_rules_tenant_ruleset_priority_idx ON route_rules USING btree (tenant_id, rule_set_id, priority, id);


--
-- Name: runtime_bindings_pending_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX runtime_bindings_pending_idx ON runtime_bindings USING btree (updated_at, id) WHERE (status = ANY (ARRAY['pending'::text, 'stopping'::text]));


--
-- Name: runtime_bindings_resource_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX runtime_bindings_resource_idx ON runtime_bindings USING btree (tenant_id, resource_type, resource_id);


--
-- Name: runtime_bindings_runtime_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX runtime_bindings_runtime_idx ON runtime_bindings USING btree (tenant_id, runtime_type, runtime_id);


--
-- Name: saved_queries_tenant_id_uidx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX saved_queries_tenant_id_uidx ON saved_queries USING btree (tenant_id, id);


--
-- Name: share_access_logs_device_window_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX share_access_logs_device_window_idx ON share_access_logs USING btree (tenant_id, share_id, accessed_at DESC, remote_hash) WHERE ((status = ANY (ARRAY[200, 304])) AND (remote_hash IS NOT NULL));


--
-- Name: share_access_logs_share_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX share_access_logs_share_idx ON share_access_logs USING btree (tenant_id, share_id, accessed_at DESC);


--
-- Name: shares_tenant_created_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX shares_tenant_created_idx ON shares USING btree (tenant_id, created_at DESC);


--
-- Name: shares_token_hash_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX shares_token_hash_idx ON shares USING btree (token_hash);


--
-- Name: sightings_node_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sightings_node_idx ON sightings USING btree (tenant_id, node_id);


--
-- Name: sightings_source_seen_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sightings_source_seen_idx ON sightings USING btree (tenant_id, source_id, last_seen_at DESC);


--
-- Name: source_snapshots_source_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX source_snapshots_source_idx ON source_snapshots USING btree (tenant_id, source_id, fetched_at DESC);


--
-- Name: sources_tenant_archived_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sources_tenant_archived_idx ON sources USING btree (tenant_id, archived_at) WHERE (archived_at IS NOT NULL);


--
-- Name: sources_tenant_category_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sources_tenant_category_idx ON sources USING btree (tenant_id, category);


--
-- Name: sources_tenant_enabled_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sources_tenant_enabled_idx ON sources USING btree (tenant_id, enabled);


--
-- Name: sources_tenant_kind_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX sources_tenant_kind_idx ON sources USING btree (tenant_id, kind);


--
-- Name: tag_rules_tenant_priority_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tag_rules_tenant_priority_idx ON tag_rules USING btree (tenant_id, priority, id);


--
-- Name: tags_tenant_namespace_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tags_tenant_namespace_idx ON tags USING btree (tenant_id, namespace);


--
-- Name: tenant_members_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tenant_members_user_idx ON tenant_members USING btree (user_id);


--
-- Name: tier_transitions_node_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tier_transitions_node_idx ON tier_transitions USING btree (tenant_id, node_id, created_at DESC);


--
-- Name: tier_transitions_tenant_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX tier_transitions_tenant_idx ON tier_transitions USING btree (tenant_id, created_at DESC);


--
-- Name: vantages_tenant_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX vantages_tenant_idx ON vantages USING btree (tenant_id);


--
-- Name: probe_results_2026_12_pkey; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_pkey ATTACH PARTITION probe_results_2026_12_pkey;


--
-- Name: probe_results_2026_12_tenant_id_node_id_level_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_level_idx ATTACH PARTITION probe_results_2026_12_tenant_id_node_id_level_probed_at_idx;


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_idx ATTACH PARTITION probe_results_2026_12_tenant_id_node_id_probed_at_idx;


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx1; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_latency_idx ATTACH PARTITION probe_results_2026_12_tenant_id_node_id_probed_at_idx1;


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx2; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_throughput_idx ATTACH PARTITION probe_results_2026_12_tenant_id_node_id_probed_at_idx2;


--
-- Name: probe_results_2026_12_tenant_id_node_id_probed_at_idx3; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_exit_idx ATTACH PARTITION probe_results_2026_12_tenant_id_node_id_probed_at_idx3;


--
-- Name: probe_results_2026_12_tenant_id_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_tenant_probed_idx ATTACH PARTITION probe_results_2026_12_tenant_id_probed_at_idx;


--
-- Name: probe_results_2027_01_pkey; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_pkey ATTACH PARTITION probe_results_2027_01_pkey;


--
-- Name: probe_results_2027_01_tenant_id_node_id_level_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_level_idx ATTACH PARTITION probe_results_2027_01_tenant_id_node_id_level_probed_at_idx;


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_idx ATTACH PARTITION probe_results_2027_01_tenant_id_node_id_probed_at_idx;


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx1; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_latency_idx ATTACH PARTITION probe_results_2027_01_tenant_id_node_id_probed_at_idx1;


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx2; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_throughput_idx ATTACH PARTITION probe_results_2027_01_tenant_id_node_id_probed_at_idx2;


--
-- Name: probe_results_2027_01_tenant_id_node_id_probed_at_idx3; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_exit_idx ATTACH PARTITION probe_results_2027_01_tenant_id_node_id_probed_at_idx3;


--
-- Name: probe_results_2027_01_tenant_id_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_tenant_probed_idx ATTACH PARTITION probe_results_2027_01_tenant_id_probed_at_idx;


--
-- Name: probe_results_default_pkey; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_pkey ATTACH PARTITION probe_results_default_pkey;


--
-- Name: probe_results_default_tenant_id_node_id_level_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_level_idx ATTACH PARTITION probe_results_default_tenant_id_node_id_level_probed_at_idx;


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_idx ATTACH PARTITION probe_results_default_tenant_id_node_id_probed_at_idx;


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx1; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_latency_idx ATTACH PARTITION probe_results_default_tenant_id_node_id_probed_at_idx1;


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx2; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_throughput_idx ATTACH PARTITION probe_results_default_tenant_id_node_id_probed_at_idx2;


--
-- Name: probe_results_default_tenant_id_node_id_probed_at_idx3; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_node_exit_idx ATTACH PARTITION probe_results_default_tenant_id_node_id_probed_at_idx3;


--
-- Name: probe_results_default_tenant_id_probed_at_idx; Type: INDEX ATTACH; Schema: public; Owner: -
--

ALTER INDEX probe_results_tenant_probed_idx ATTACH PARTITION probe_results_default_tenant_id_probed_at_idx;


--
-- Name: auth_sessions auth_sessions_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY auth_sessions
    ADD CONSTRAINT auth_sessions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: auth_sessions auth_sessions_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY auth_sessions
    ADD CONSTRAINT auth_sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;


--
-- Name: chain_hops chain_hops_tenant_id_chain_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chain_hops
    ADD CONSTRAINT chain_hops_tenant_id_chain_id_fkey FOREIGN KEY (tenant_id, chain_id) REFERENCES chains(tenant_id, id) ON DELETE CASCADE;


--
-- Name: chain_probe_requests chain_probe_requests_tenant_id_chain_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chain_probe_requests
    ADD CONSTRAINT chain_probe_requests_tenant_id_chain_id_fkey FOREIGN KEY (tenant_id, chain_id) REFERENCES chains(tenant_id, id) ON DELETE CASCADE;


--
-- Name: chain_probe_requests chain_probe_requests_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chain_probe_requests
    ADD CONSTRAINT chain_probe_requests_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: chains chains_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY chains
    ADD CONSTRAINT chains_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: config_versions config_versions_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY config_versions
    ADD CONSTRAINT config_versions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: delivery_templates delivery_templates_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY delivery_templates
    ADD CONSTRAINT delivery_templates_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: detection_plans detection_plans_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_plans
    ADD CONSTRAINT detection_plans_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: detection_results detection_results_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_results
    ADD CONSTRAINT detection_results_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: detection_results detection_results_tenant_id_plan_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_results
    ADD CONSTRAINT detection_results_tenant_id_plan_id_fkey FOREIGN KEY (tenant_id, plan_id) REFERENCES detection_plans(tenant_id, id) ON DELETE CASCADE;


--
-- Name: detection_target_configs detection_target_configs_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY detection_target_configs
    ADD CONSTRAINT detection_target_configs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: gateway_connection_logs gateway_connection_logs_tenant_id_pool_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_connection_logs
    ADD CONSTRAINT gateway_connection_logs_tenant_id_pool_id_fkey FOREIGN KEY (tenant_id, pool_id) REFERENCES pools(tenant_id, id) ON DELETE CASCADE;


--
-- Name: gateway_runtime_events gateway_runtime_events_tenant_id_config_version_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_runtime_events
    ADD CONSTRAINT gateway_runtime_events_tenant_id_config_version_id_fkey FOREIGN KEY (tenant_id, config_version_id) REFERENCES config_versions(tenant_id, id) ON DELETE SET NULL (config_version_id);


--
-- Name: gateway_runtime_events gateway_runtime_events_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_runtime_events
    ADD CONSTRAINT gateway_runtime_events_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: gateway_usage_daily gateway_usage_daily_tenant_id_pool_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY gateway_usage_daily
    ADD CONSTRAINT gateway_usage_daily_tenant_id_pool_id_fkey FOREIGN KEY (tenant_id, pool_id) REFERENCES pools(tenant_id, id) ON DELETE CASCADE;


--
-- Name: host_entries host_entries_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY host_entries
    ADD CONSTRAINT host_entries_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: ingest_errors ingest_errors_snapshot_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY ingest_errors
    ADD CONSTRAINT ingest_errors_snapshot_id_fkey FOREIGN KEY (snapshot_id) REFERENCES source_snapshots(id) ON DELETE SET NULL;


--
-- Name: ingest_errors ingest_errors_tenant_id_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY ingest_errors
    ADD CONSTRAINT ingest_errors_tenant_id_source_id_fkey FOREIGN KEY (tenant_id, source_id) REFERENCES sources(tenant_id, id) ON DELETE CASCADE;


--
-- Name: inspection_job_items inspection_job_items_tenant_id_job_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_job_items
    ADD CONSTRAINT inspection_job_items_tenant_id_job_id_fkey FOREIGN KEY (tenant_id, job_id) REFERENCES inspection_jobs(tenant_id, id) ON DELETE CASCADE;


--
-- Name: inspection_job_items inspection_job_items_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_job_items
    ADD CONSTRAINT inspection_job_items_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: inspection_jobs inspection_jobs_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_jobs
    ADD CONSTRAINT inspection_jobs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: inspection_policies inspection_policies_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_policies
    ADD CONSTRAINT inspection_policies_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: inspection_schedules inspection_schedules_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY inspection_schedules
    ADD CONSTRAINT inspection_schedules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: node_inspection_runs node_inspection_runs_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspection_runs
    ADD CONSTRAINT node_inspection_runs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: node_inspection_runs node_inspection_runs_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspection_runs
    ADD CONSTRAINT node_inspection_runs_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: node_inspections node_inspections_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspections
    ADD CONSTRAINT node_inspections_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: node_inspections node_inspections_tenant_node_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_inspections
    ADD CONSTRAINT node_inspections_tenant_node_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: node_secrets node_secrets_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_secrets
    ADD CONSTRAINT node_secrets_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: node_secrets node_secrets_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_secrets
    ADD CONSTRAINT node_secrets_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: node_tags node_tags_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_tags
    ADD CONSTRAINT node_tags_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: node_tags node_tags_tenant_id_tag_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY node_tags
    ADD CONSTRAINT node_tags_tenant_id_tag_id_fkey FOREIGN KEY (tenant_id, tag_id) REFERENCES tags(tenant_id, id) ON DELETE CASCADE;


--
-- Name: nodes nodes_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY nodes
    ADD CONSTRAINT nodes_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: pools pools_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY pools
    ADD CONSTRAINT pools_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: pools pools_tenant_id_saved_query_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY pools
    ADD CONSTRAINT pools_tenant_id_saved_query_id_fkey FOREIGN KEY (tenant_id, saved_query_id) REFERENCES saved_queries(tenant_id, id) ON DELETE SET NULL (saved_query_id);


--
-- Name: probe_global_usage_daily probe_global_usage_daily_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_global_usage_daily
    ADD CONSTRAINT probe_global_usage_daily_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: probe_results probe_results_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE probe_results
    ADD CONSTRAINT probe_results_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: probe_results probe_results_vantage_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE probe_results
    ADD CONSTRAINT probe_results_vantage_id_fkey FOREIGN KEY (vantage_id) REFERENCES vantages(id);


--
-- Name: probe_schedule probe_schedule_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_schedule
    ADD CONSTRAINT probe_schedule_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: probe_source_usage_daily probe_source_usage_daily_tenant_id_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY probe_source_usage_daily
    ADD CONSTRAINT probe_source_usage_daily_tenant_id_source_id_fkey FOREIGN KEY (tenant_id, source_id) REFERENCES sources(tenant_id, id) ON DELETE CASCADE;


--
-- Name: route_rules route_rules_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY route_rules
    ADD CONSTRAINT route_rules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: runtime_bindings runtime_bindings_tenant_id_config_version_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY runtime_bindings
    ADD CONSTRAINT runtime_bindings_tenant_id_config_version_id_fkey FOREIGN KEY (tenant_id, config_version_id) REFERENCES config_versions(tenant_id, id) ON DELETE SET NULL (config_version_id);


--
-- Name: runtime_bindings runtime_bindings_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY runtime_bindings
    ADD CONSTRAINT runtime_bindings_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: saved_queries saved_queries_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY saved_queries
    ADD CONSTRAINT saved_queries_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: share_access_logs share_access_logs_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY share_access_logs
    ADD CONSTRAINT share_access_logs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: share_access_logs share_access_logs_tenant_id_share_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY share_access_logs
    ADD CONSTRAINT share_access_logs_tenant_id_share_id_fkey FOREIGN KEY (tenant_id, share_id) REFERENCES shares(tenant_id, id) ON DELETE CASCADE;


--
-- Name: shares shares_template_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY shares
    ADD CONSTRAINT shares_template_id_fkey FOREIGN KEY (template_id) REFERENCES delivery_templates(id) ON DELETE SET NULL;


--
-- Name: shares shares_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY shares
    ADD CONSTRAINT shares_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: shares shares_tenant_id_saved_query_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY shares
    ADD CONSTRAINT shares_tenant_id_saved_query_id_fkey FOREIGN KEY (tenant_id, saved_query_id) REFERENCES saved_queries(tenant_id, id) ON DELETE SET NULL (saved_query_id);


--
-- Name: sightings sightings_snapshot_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sightings
    ADD CONSTRAINT sightings_snapshot_id_fkey FOREIGN KEY (snapshot_id) REFERENCES source_snapshots(id) ON DELETE SET NULL;


--
-- Name: sightings sightings_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sightings
    ADD CONSTRAINT sightings_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: sightings sightings_tenant_id_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sightings
    ADD CONSTRAINT sightings_tenant_id_source_id_fkey FOREIGN KEY (tenant_id, source_id) REFERENCES sources(tenant_id, id) ON DELETE CASCADE;


--
-- Name: source_snapshots source_snapshots_tenant_id_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY source_snapshots
    ADD CONSTRAINT source_snapshots_tenant_id_source_id_fkey FOREIGN KEY (tenant_id, source_id) REFERENCES sources(tenant_id, id) ON DELETE CASCADE;


--
-- Name: sources sources_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY sources
    ADD CONSTRAINT sources_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: tag_rules tag_rules_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tag_rules
    ADD CONSTRAINT tag_rules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: tags tags_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tags
    ADD CONSTRAINT tags_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: tenant_members tenant_members_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tenant_members
    ADD CONSTRAINT tenant_members_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- Name: tenant_members tenant_members_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tenant_members
    ADD CONSTRAINT tenant_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;


--
-- Name: tier_transitions tier_transitions_tenant_id_node_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY tier_transitions
    ADD CONSTRAINT tier_transitions_tenant_id_node_id_fkey FOREIGN KEY (tenant_id, node_id) REFERENCES nodes(tenant_id, id) ON DELETE CASCADE;


--
-- Name: vantages vantages_tenant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY vantages
    ADD CONSTRAINT vantages_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;


--
-- PostgreSQL database dump complete
--



-- MVP runs one platform observation point (D-022). The id is stable so
-- workers and tests can reference it without a lookup.
INSERT INTO vantages (id, name, scope, tenant_id, network, status)
VALUES ('00000000-0000-0000-0000-0000000000a1', 'platform', 'platform', NULL, 'local', 'online')
ON CONFLICT (id) DO NOTHING;

-- Route-rule set & template/pool foreign keys
ALTER TABLE ONLY route_rule_sets
    ADD CONSTRAINT route_rule_sets_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY delivery_templates
    ADD CONSTRAINT delivery_templates_rule_set_fkey FOREIGN KEY (tenant_id, route_rule_set_id) REFERENCES route_rule_sets(tenant_id, id) ON DELETE SET NULL;

ALTER TABLE ONLY pools
    ADD CONSTRAINT pools_route_rule_set_fkey FOREIGN KEY (tenant_id, route_rule_set_id) REFERENCES route_rule_sets(tenant_id, id) ON DELETE SET NULL;

ALTER TABLE ONLY route_rules
    ADD CONSTRAINT route_rules_tenant_ruleset_fkey FOREIGN KEY (tenant_id, rule_set_id) REFERENCES route_rule_sets(tenant_id, id) ON DELETE CASCADE;

-- External API tokens
CREATE TABLE api_tokens (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    name text NOT NULL,
    token_prefix text NOT NULL,
    token_hash text NOT NULL,
    scopes text[] DEFAULT '{}'::text[] NOT NULL,
    expires_at timestamp with time zone,
    last_used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    revoked_at timestamp with time zone,
    CONSTRAINT api_tokens_pkey PRIMARY KEY (id),
    CONSTRAINT api_tokens_name_check CHECK ((btrim(name) <> ''::text)),
    CONSTRAINT api_tokens_token_hash_key UNIQUE (token_hash),
    CONSTRAINT api_tokens_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE,
    CONSTRAINT api_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX api_tokens_tenant_created_idx ON api_tokens USING btree (tenant_id, created_at DESC);
CREATE INDEX api_tokens_expires_idx ON api_tokens USING btree (expires_at) WHERE (expires_at IS NOT NULL);

-- Single-admin system settings & access-key login
CREATE TABLE system_settings (
    id integer PRIMARY KEY CHECK (id = 1),
    site_name text NOT NULL DEFAULT 'HaoMesh',
    site_icon text NOT NULL DEFAULT '',
    session_ttl_hours integer NOT NULL DEFAULT 168,
    totp_enabled boolean NOT NULL DEFAULT false,
    totp_secret_enc text NOT NULL DEFAULT '',
    login_key_hash text NOT NULL DEFAULT '',
    updated_at timestamp with time zone NOT NULL DEFAULT now()
);

INSERT INTO system_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;
