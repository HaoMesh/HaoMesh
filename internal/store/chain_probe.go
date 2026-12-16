package store

import (
	"context"
	"errors"
	"fmt"
	"nodehub/internal/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ChainProbeRequest is one active end-to-end chain probe requested by the API
// and executed by the gateway daemon.
// ChainProbeRequest is the neutral DTO (see internal/model).
type ChainProbeRequest = model.ChainProbeRequest

type ChainProbeRepository struct {
	store *Store
}

func NewChainProbeRepository(s *Store) *ChainProbeRepository {
	return &ChainProbeRepository{store: s}
}

// Create records a pending probe request for a chain in the same tenant.
func (r *ChainProbeRepository) Create(ctx context.Context, scope TenantScope, chainID, testURL string) (*ChainProbeRequest, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	chainID, err := parseUUID("chain id", chainID)
	if err != nil {
		return nil, err
	}
	testURL = strings.TrimSpace(testURL)
	if testURL == "" {
		return nil, errors.New("chain probe test URL is required")
	}
	var exists bool
	err = r.store.pool.QueryRow(ctx,
		`SELECT true FROM chains WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, chainID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("check chain probe target: %w", err)
	}
	row := r.store.pool.QueryRow(ctx,
		`INSERT INTO chain_probe_requests (id, tenant_id, chain_id, test_url)
		 VALUES ($1,$2,$3,$4)
		 RETURNING `+chainProbeColumns,
		uuid.NewString(), scope.TenantID, chainID, testURL)
	return scanChainProbe(row)
}

// ClaimPending claims one pending request. An empty tenantID claims across all
// tenants for the gateway daemon; a non-empty value restricts the claim to that
// tenant. The returned TenantID is authoritative for all follow-up reads.
func (r *ChainProbeRepository) ClaimPending(ctx context.Context, tenantID string) (*ChainProbeRequest, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID != "" {
		if _, err := parseUUID("tenant id", tenantID); err != nil {
			return nil, err
		}
	}
	row := r.store.pool.QueryRow(ctx,
		`UPDATE chain_probe_requests
		 SET status='running', started_at=now()
		 WHERE id = (
		   SELECT id FROM chain_probe_requests
		   WHERE status='pending' AND ($1 = '' OR tenant_id::text = $1)
		   ORDER BY requested_at ASC, id ASC
		   FOR UPDATE SKIP LOCKED
		   LIMIT 1
		 )
		 RETURNING `+chainProbeColumns, tenantID)
	out, err := scanChainProbe(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim chain probe: %w", err)
	}
	return out, nil
}

// Complete records success or failure. latency is only used on success.
func (r *ChainProbeRepository) Complete(ctx context.Context, id string, latencyMS int, errorCode, errorMessage string) error {
	id, err := parseUUID("chain probe id", id)
	if err != nil {
		return err
	}
	status := "success"
	if strings.TrimSpace(errorCode) != "" || latencyMS <= 0 {
		status = "failed"
	}
	errorMessage = truncateChainProbeError(errorMessage)
	var latency any
	if status == "success" {
		latency = latencyMS
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE chain_probe_requests
		 SET status=$2, finished_at=now(), latency_ms=$3, error_code=$4, error_message=$5
		 WHERE id=$1`,
		id, status, latency, strings.TrimSpace(errorCode), errorMessage)
	if err != nil {
		return fmt.Errorf("complete chain probe: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// FailStaleRunning marks probes abandoned by a previous gateway process as
// failed. It is called once when the daemon starts so the UI never shows a
// permanently running request after a crash or restart.
func (r *ChainProbeRepository) FailStaleRunning(ctx context.Context, olderThan time.Duration) (int64, error) {
	if olderThan <= 0 {
		olderThan = 10 * time.Minute
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE chain_probe_requests
		 SET status='failed', finished_at=now(),
		     error_code='probe_interrupted',
		     error_message='gateway restarted before the probe completed'
		 WHERE status='running' AND started_at < $1`,
		time.Now().Add(-olderThan))
	if err != nil {
		return 0, fmt.Errorf("fail stale chain probes: %w", err)
	}
	return tag.RowsAffected(), nil
}

// LatestForChain returns the newest request for a tenant-scoped chain, or nil.
func (r *ChainProbeRepository) LatestForChain(ctx context.Context, scope TenantScope, chainID string) (*ChainProbeRequest, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	chainID, err := parseUUID("chain id", chainID)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+chainProbeColumns+`
		 FROM chain_probe_requests
		 WHERE tenant_id=$1 AND chain_id=$2
		 ORDER BY requested_at DESC, id DESC
		 LIMIT 1`, scope.TenantID, chainID)
	out, err := scanChainProbe(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest chain probe: %w", err)
	}
	return out, nil
}

const chainProbeColumns = `id::text, tenant_id::text, chain_id::text, status, test_url,
	requested_at, started_at, finished_at, latency_ms, error_code, error_message`

type chainProbeScanner interface {
	Scan(dest ...any) error
}

func scanChainProbe(row chainProbeScanner) (*ChainProbeRequest, error) {
	var out ChainProbeRequest
	var started, finished pgtype.Timestamptz
	var latency pgtype.Int4
	if err := row.Scan(&out.ID, &out.TenantID, &out.ChainID, &out.Status, &out.TestURL,
		&out.RequestedAt, &started, &finished, &latency, &out.ErrorCode, &out.ErrorMessage); err != nil {
		return nil, err
	}
	if started.Valid {
		t := started.Time
		out.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		out.FinishedAt = &t
	}
	if latency.Valid {
		n := int(latency.Int32)
		out.LatencyMS = &n
	}
	return &out, nil
}

func truncateChainProbeError(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
	if len(s) > 1024 {
		return s[:1024]
	}
	return s
}
