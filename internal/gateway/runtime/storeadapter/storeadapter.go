// Package storeadapter implements the gateway runtime Store port on top of
// PostgreSQL. It is the only gateway/runtime-related package allowed to import
// storage; cmd/gateway wires it into the reconciler.
package storeadapter

import (
	"context"
	"time"

	gwruntime "haomesh/internal/gateway/runtime"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Adapter struct {
	st *store.Store
}

func New(st *store.Store) *Adapter {
	return &Adapter{st: st}
}

func (a *Adapter) ListRuntimeBindingsForReconcile(ctx context.Context) ([]gwruntime.Binding, error) {
	rows, err := store.NewGatewayRepository(a.st).ListRuntimeBindingsForReconcile(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]gwruntime.Binding, 0, len(rows))
	for _, row := range rows {
		out = append(out, toBinding(row))
	}
	return out, nil
}

func toBinding(row store.RuntimeBinding) gwruntime.Binding {
	return gwruntime.Binding{
		ID:              row.ID,
		TenantID:        row.TenantID,
		ResourceType:    row.ResourceType,
		ResourceID:      row.ResourceID,
		ConfigVersionID: row.ConfigVersionID,
		DesiredAction:   row.DesiredAction,
		Status:          row.Status,
	}
}

func (a *Adapter) GetConfigVersion(ctx context.Context, scope tenancy.Scope, id string) (gwruntime.ConfigVersion, error) {
	row, err := store.NewGatewayRepository(a.st).GetConfigVersion(ctx, scope, id)
	if err != nil {
		return gwruntime.ConfigVersion{}, err
	}
	return gwruntime.ConfigVersion{
		ID:                row.ID,
		TenantID:          row.TenantID,
		Version:           row.Version,
		ContentCiphertext: row.ContentCiphertext,
		ContentNonce:      row.ContentNonce,
		KeyVersion:        row.KeyVersion,
		Checksum:          row.Checksum,
	}, nil
}

func (a *Adapter) GetPool(ctx context.Context, scope tenancy.Scope, id string) (gwruntime.Pool, error) {
	row, err := store.NewPoolRepository(a.st).Get(ctx, scope, id)
	if err != nil {
		return gwruntime.Pool{}, err
	}
	return gwruntime.Pool{
		ID:              row.ID,
		TenantID:        row.TenantID,
		Name:            row.Name,
		Enabled:         row.Enabled,
		RateLimitBPS:    row.RateLimitBPS,
		DailyQuotaBytes: row.DailyQuotaBytes,
	}, nil
}

func (a *Adapter) GetUsageToday(ctx context.Context, scope tenancy.Scope, poolID string) ([]gwruntime.UsageRow, error) {
	rows, err := store.NewUsageRepository(a.st).GetUsageToday(ctx, scope, poolID)
	if err != nil {
		return nil, err
	}
	out := make([]gwruntime.UsageRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, gwruntime.UsageRow{
			Username:      row.Username,
			UploadBytes:   row.UploadBytes,
			DownloadBytes: row.DownloadBytes,
		})
	}
	return out, nil
}

func (a *Adapter) AddUsage(ctx context.Context, scope tenancy.Scope, poolID, username string, uploadDelta, downloadDelta, connectionsDelta int64) error {
	return store.NewUsageRepository(a.st).AddUsage(ctx, scope, poolID, username,
		uploadDelta, downloadDelta, connectionsDelta)
}

func (a *Adapter) UpsertConnection(ctx context.Context, scope tenancy.Scope, poolID string, in gwruntime.ConnectionInput) error {
	return store.NewConnectionLogRepository(a.st).Upsert(ctx, scope, poolID, store.ConnectionLogInput{
		ConnectionID:  in.ConnectionID,
		Username:      in.Username,
		StartedAt:     in.StartedAt,
		UploadBytes:   in.UploadBytes,
		DownloadBytes: in.DownloadBytes,
		LastSeenAt:    in.LastSeenAt,
	})
}

func (a *Adapter) CloseConnection(ctx context.Context, scope tenancy.Scope, poolID, connectionID string, uploadBytes, downloadBytes int64, endedAt time.Time) error {
	return store.NewConnectionLogRepository(a.st).Close(ctx, scope, poolID, connectionID,
		uploadBytes, downloadBytes, endedAt)
}

func (a *Adapter) MarkRuntimeStopped(ctx context.Context, bindingID string) error {
	return store.NewGatewayRepository(a.st).MarkRuntimeStopped(ctx, bindingID)
}
func (a *Adapter) MarkRuntimeHealth(ctx context.Context, bindingID string) error {
	return store.NewGatewayRepository(a.st).MarkRuntimeHealth(ctx, bindingID)
}
func (a *Adapter) MarkRuntimeError(ctx context.Context, bindingID, message string) error {
	return store.NewGatewayRepository(a.st).MarkRuntimeError(ctx, bindingID, message)
}
func (a *Adapter) MarkRuntimeActive(ctx context.Context, bindingID, runtimeID, versionID string) error {
	return store.NewGatewayRepository(a.st).MarkRuntimeActive(ctx, bindingID, runtimeID, versionID)
}
func (a *Adapter) MarkRuntimeQuotaExceeded(ctx context.Context, bindingID, message string) error {
	return store.NewGatewayRepository(a.st).MarkRuntimeQuotaExceeded(ctx, bindingID, message)
}

var _ gwruntime.Store = (*Adapter)(nil)
