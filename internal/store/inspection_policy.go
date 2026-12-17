package store

import (
	"context"
	"errors"
	"fmt"
	"haomesh/internal/model"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

var ErrInvalidInspectionPolicy = model.ErrInvalidInspectionPolicy

// InspectionPolicy controls tenant-level anti-risk-control concurrency and
// strict real-usability connectivity checks (avoiding false-positive latency).
type InspectionPolicy = model.InspectionPolicy

// InspectionPolicyPreset is a curated GitHub-recommended configuration profile.
type InspectionPolicyPreset = model.InspectionPolicyPreset

func DefaultInspectionPolicy(tenantID string) InspectionPolicy {
	return model.DefaultInspectionPolicy(tenantID)
}

type UpsertInspectionPolicyInput = model.UpsertInspectionPolicyInput

type InspectionPolicyRepository struct {
	store *Store
}

func NewInspectionPolicyRepository(s *Store) *InspectionPolicyRepository {
	return &InspectionPolicyRepository{store: s}
}

func (r *InspectionPolicyRepository) Get(ctx context.Context, scope TenantScope) (InspectionPolicy, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return DefaultInspectionPolicy(scope.TenantID), nil
	}
	if err := scope.Validate(); err != nil {
		return InspectionPolicy{}, err
	}
	var out InspectionPolicy
	err := r.store.pool.QueryRow(ctx, `
		SELECT tenant_id::text, concurrency, node_interval_ms,
		       paid_concurrency, paid_interval_ms, free_concurrency,
		       strict_connectivity, google_verify_url, payload_verify_url,
		       preset_id, source_label, source_url, updated_at
		FROM inspection_policies
		WHERE tenant_id = $1
	`, scope.TenantID).Scan(
		&out.TenantID, &out.Concurrency, &out.NodeIntervalMs,
		&out.PaidConcurrency, &out.PaidIntervalMs, &out.FreeConcurrency,
		&out.StrictConnectivity, &out.GoogleVerifyURL, &out.PayloadVerifyURL,
		&out.PresetID, &out.SourceLabel, &out.SourceURL, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultInspectionPolicy(scope.TenantID), nil
	}
	if err != nil {
		return InspectionPolicy{}, fmt.Errorf("get inspection policy: %w", err)
	}
	return out, nil
}

func normalizeInspectionPolicyURL(raw, field string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", nil
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: %s must be an http or https URL", ErrInvalidInspectionPolicy, field)
	}
	return u, nil
}

func (r *InspectionPolicyRepository) Upsert(ctx context.Context, scope TenantScope, in UpsertInspectionPolicyInput) (InspectionPolicy, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return InspectionPolicy{}, fmt.Errorf("store is not configured")
	}
	if err := scope.Validate(); err != nil {
		return InspectionPolicy{}, err
	}
	if in.PaidConcurrency < 1 || in.PaidConcurrency > 8 {
		return InspectionPolicy{}, fmt.Errorf("%w: paidConcurrency must be between 1 and 8", ErrInvalidInspectionPolicy)
	}
	if in.PaidIntervalMs < 0 || in.PaidIntervalMs > 15000 {
		return InspectionPolicy{}, fmt.Errorf("%w: paidIntervalMs must be between 0 and 15000", ErrInvalidInspectionPolicy)
	}
	if in.FreeConcurrency < 1 || in.FreeConcurrency > 64 {
		return InspectionPolicy{}, fmt.Errorf("%w: freeConcurrency must be between 1 and 64", ErrInvalidInspectionPolicy)
	}
	googleURL, err := normalizeInspectionPolicyURL(in.GoogleVerifyURL, "googleVerifyUrl")
	if err != nil {
		return InspectionPolicy{}, err
	}
	payloadURL, err := normalizeInspectionPolicyURL(in.PayloadVerifyURL, "payloadVerifyUrl")
	if err != nil {
		return InspectionPolicy{}, err
	}
	sourceURL, err := normalizeInspectionPolicyURL(in.SourceURL, "sourceUrl")
	if err != nil {
		return InspectionPolicy{}, err
	}
	presetID := strings.TrimSpace(in.PresetID)
	if presetID == "" {
		presetID = "custom"
	}
	sourceLabel := strings.TrimSpace(in.SourceLabel)

	var out InspectionPolicy
	err = r.store.pool.QueryRow(ctx, `
		INSERT INTO inspection_policies (
			tenant_id, concurrency, node_interval_ms,
			paid_concurrency, paid_interval_ms, free_concurrency,
			strict_connectivity, google_verify_url, payload_verify_url,
			preset_id, source_label, source_url, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,now())
		ON CONFLICT (tenant_id) DO UPDATE SET
			concurrency = EXCLUDED.concurrency,
			node_interval_ms = EXCLUDED.node_interval_ms,
			paid_concurrency = EXCLUDED.paid_concurrency,
			paid_interval_ms = EXCLUDED.paid_interval_ms,
			free_concurrency = EXCLUDED.free_concurrency,
			strict_connectivity = EXCLUDED.strict_connectivity,
			google_verify_url = EXCLUDED.google_verify_url,
			payload_verify_url = EXCLUDED.payload_verify_url,
			preset_id = EXCLUDED.preset_id,
			source_label = EXCLUDED.source_label,
			source_url = EXCLUDED.source_url,
			updated_at = now()
		RETURNING tenant_id::text, concurrency, node_interval_ms,
		          paid_concurrency, paid_interval_ms, free_concurrency,
		          strict_connectivity, google_verify_url, payload_verify_url,
		          preset_id, source_label, source_url, updated_at
	`, scope.TenantID, in.Concurrency, in.NodeIntervalMs,
		in.PaidConcurrency, in.PaidIntervalMs, in.FreeConcurrency,
		in.StrictConnectivity, googleURL, payloadURL, presetID, sourceLabel, sourceURL).Scan(
		&out.TenantID, &out.Concurrency, &out.NodeIntervalMs,
		&out.PaidConcurrency, &out.PaidIntervalMs, &out.FreeConcurrency,
		&out.StrictConnectivity, &out.GoogleVerifyURL, &out.PayloadVerifyURL,
		&out.PresetID, &out.SourceLabel, &out.SourceURL, &out.UpdatedAt,
	)
	if err != nil {
		return InspectionPolicy{}, fmt.Errorf("upsert inspection policy: %w", err)
	}
	return out, nil
}
