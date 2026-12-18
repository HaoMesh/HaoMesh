package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"haomesh/internal/model"

	"github.com/jackc/pgx/v5"
)

// ShareDeviceRepository manages the per-share device allowlist.
type ShareDeviceRepository struct {
	store *Store
}

func NewShareDeviceRepository(s *Store) *ShareDeviceRepository {
	return &ShareDeviceRepository{store: s}
}

func normalizeDeviceHash(value string) (string, error) {
	hash := strings.ToLower(strings.TrimSpace(value))
	if len(hash) != 64 {
		return "", errors.New("device hash must be 64 hex characters")
	}
	for _, r := range hash {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return "", errors.New("device hash must be 64 hex characters")
		}
	}
	return hash, nil
}

func (r *ShareDeviceRepository) List(ctx context.Context, scope TenantScope, shareID string) ([]model.ShareDeviceBinding, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	share, err := parseUUID("share id", shareID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT device_hash, label, created_at FROM share_device_bindings
		 WHERE tenant_id=$1 AND share_id=$2 ORDER BY created_at DESC`, scope.TenantID, share)
	if err != nil {
		return nil, fmt.Errorf("list share devices: %w", err)
	}
	defer rows.Close()
	out := make([]model.ShareDeviceBinding, 0)
	for rows.Next() {
		var d model.ShareDeviceBinding
		if err := rows.Scan(&d.DeviceHash, &d.Label, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *ShareDeviceRepository) Add(ctx context.Context, scope TenantScope, shareID, deviceHash, label string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	share, err := parseUUID("share id", shareID)
	if err != nil {
		return ErrNotFound
	}
	hash, err := normalizeDeviceHash(deviceHash)
	if err != nil {
		return err
	}
	var exists bool
	if err := r.store.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM shares WHERE tenant_id=$1 AND id=$2)`, scope.TenantID, share).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	if _, err := r.store.pool.Exec(ctx,
		`INSERT INTO share_device_bindings (tenant_id, share_id, device_hash, label)
		 VALUES ($1,$2,$3,$4)
		 ON CONFLICT (tenant_id, share_id, device_hash) DO UPDATE SET label=EXCLUDED.label`,
		scope.TenantID, share, hash, strings.TrimSpace(label)); err != nil {
		return fmt.Errorf("add share device: %w", err)
	}
	return nil
}

func (r *ShareDeviceRepository) Delete(ctx context.Context, scope TenantScope, shareID, deviceHash string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	share, err := parseUUID("share id", shareID)
	if err != nil {
		return ErrNotFound
	}
	hash, err := normalizeDeviceHash(deviceHash)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM share_device_bindings WHERE tenant_id=$1 AND share_id=$2 AND device_hash=$3`,
		scope.TenantID, share, hash)
	if err != nil {
		return fmt.Errorf("delete share device: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeviceAllowed reports whether the derived device hash may fetch the share.
// A share without bindings is unrestricted; a share with bindings only allows
// matching hashes.
func (r *ShareDeviceRepository) DeviceAllowed(ctx context.Context, scope TenantScope, shareID, deviceHash string) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	share, err := parseUUID("share id", shareID)
	if err != nil {
		return false, ErrNotFound
	}
	hash, err := normalizeDeviceHash(deviceHash)
	if err != nil {
		return false, nil
	}
	var hasBindings bool
	if err := r.store.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM share_device_bindings WHERE tenant_id=$1 AND share_id=$2)`,
		scope.TenantID, share).Scan(&hasBindings); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return false, err
	}
	if !hasBindings {
		return true, nil
	}
	var matched bool
	if err := r.store.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM share_device_bindings WHERE tenant_id=$1 AND share_id=$2 AND device_hash=$3)`,
		scope.TenantID, share, hash).Scan(&matched); err != nil {
		return false, err
	}
	return matched, nil
}
