package store

import (
	"context"
	"fmt"
	"time"

	"haomesh/internal/model"

	"github.com/google/uuid"
)

// Snapshot is the neutral DTO (see internal/model).
type Snapshot = model.Snapshot

type SnapshotRepository struct {
	store *Store
}

func NewSnapshotRepository(s *Store) *SnapshotRepository {
	return &SnapshotRepository{store: s}
}

func (r *SnapshotRepository) Create(ctx context.Context, scope TenantScope, snap Snapshot) (*Snapshot, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(snap.SourceID); err != nil {
		return nil, fmt.Errorf("invalid source id: %w", err)
	}
	if snap.ID == "" {
		snap.ID = uuid.NewString()
	}
	if snap.Status == "" {
		snap.Status = "success"
	}
	if snap.FetchedAt.IsZero() {
		snap.FetchedAt = time.Now().UTC()
	}
	snap.TenantID = scope.TenantID
	if snap.SizeBytes <= 0 && snap.Content != "" {
		snap.SizeBytes = int64(len(snap.Content))
	}
	_, err := r.store.pool.Exec(ctx,
		`INSERT INTO source_snapshots
		 (id, tenant_id, source_id, fetched_at, status, http_status, etag, content_type,
		  content_hash, content_ref, content, size_bytes, entry_count, error_count)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		snap.ID, snap.TenantID, snap.SourceID, snap.FetchedAt, snap.Status, nullableInt(snap.HTTPStatus),
		nullableString(snap.ETag), nullableString(snap.ContentType), nullableString(snap.ContentHash),
		nullableString(snap.ContentRef), nullableString(snap.Content), snap.SizeBytes, snap.EntryCount, snap.ErrorCount)
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

// ListByStatus returns snapshots for one source with the given status. It is
// primarily used by integration tests to assert attempt records.
func (r *SnapshotRepository) ListByStatus(ctx context.Context, scope TenantScope, sourceID, status string) ([]Snapshot, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(sourceID); err != nil {
		return nil, fmt.Errorf("invalid source id: %w", err)
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, source_id::text, status, COALESCE(http_status,0),
		        COALESCE(etag,''), COALESCE(content_type,''), COALESCE(content_hash,''),
		        COALESCE(content_ref,''), COALESCE(content,''), size_bytes, entry_count, error_count, fetched_at
		 FROM source_snapshots
		 WHERE tenant_id=$1 AND source_id=$2 AND status=$3 ORDER BY fetched_at DESC`,
		scope.TenantID, sourceID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Snapshot
	for rows.Next() {
		var snap Snapshot
		if err := rows.Scan(&snap.ID, &snap.TenantID, &snap.SourceID, &snap.Status, &snap.HTTPStatus,
			&snap.ETag, &snap.ContentType, &snap.ContentHash, &snap.ContentRef, &snap.Content,
			&snap.SizeBytes, &snap.EntryCount, &snap.ErrorCount, &snap.FetchedAt); err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}

func (r *SnapshotRepository) UpdateResult(ctx context.Context, scope TenantScope, id, status string, entryCount, errorCount int) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("invalid snapshot id: %w", err)
	}
	_, err := r.store.pool.Exec(ctx,
		`UPDATE source_snapshots SET status=$1, entry_count=$2, error_count=$3 WHERE tenant_id=$4 AND id=$5`,
		status, entryCount, errorCount, scope.TenantID, id)
	return err
}

func nullableInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}
