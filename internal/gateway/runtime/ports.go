package runtime

import (
	"context"
	"time"

	"haomesh/internal/tenancy"
)

// The reconciler consumes desired state through the Store port. The store
// adapter lives in gateway/runtime/storeadapter and is wired by cmd/gateway;
// this package must not import storage or pool business code.

const (
	ResourceTypePool = "pool"
	StatusPending    = "pending"
	ActionStop       = "stop"
)

// Pool is the non-secret pool snapshot the runtime needs.
type Pool struct {
	ID              string
	TenantID        string
	Name            string
	Enabled         bool
	RateLimitBPS    int64
	DailyQuotaBytes int64
}

// Binding is one desired runtime binding.
type Binding struct {
	ID              string
	TenantID        string
	ResourceType    string
	ResourceID      string
	ConfigVersionID string
	DesiredAction   string
	Status          string
}

// ConfigVersion is the sealed rendered config the runtime applies.
type ConfigVersion struct {
	ID                string
	TenantID          string
	Version           int
	ContentCiphertext []byte
	ContentNonce      []byte
	KeyVersion        int
	Checksum          string
}

// UsageRow is one per-user daily usage total.
type UsageRow struct {
	Username      string
	UploadBytes   int64
	DownloadBytes int64
}

func (r UsageRow) TotalBytes() int64 { return r.UploadBytes + r.DownloadBytes }

// ConnectionInput is one per-connection snapshot.
type ConnectionInput struct {
	ConnectionID  string
	Username      string
	StartedAt     *time.Time
	UploadBytes   int64
	DownloadBytes int64
	LastSeenAt    time.Time
}

type BindingStore interface {
	ListRuntimeBindingsForReconcile(ctx context.Context) ([]Binding, error)
	MarkRuntimeStopped(ctx context.Context, bindingID string) error
	MarkRuntimeHealth(ctx context.Context, bindingID string) error
	MarkRuntimeError(ctx context.Context, bindingID, message string) error
	MarkRuntimeActive(ctx context.Context, bindingID, runtimeID, versionID string) error
	MarkRuntimeQuotaExceeded(ctx context.Context, bindingID, message string) error
}

type ConfigStore interface {
	GetConfigVersion(ctx context.Context, scope tenancy.Scope, id string) (ConfigVersion, error)
}

type PoolStore interface {
	GetPool(ctx context.Context, scope tenancy.Scope, id string) (Pool, error)
}

type UsageStore interface {
	GetUsageToday(ctx context.Context, scope tenancy.Scope, poolID string) ([]UsageRow, error)
	AddUsage(ctx context.Context, scope tenancy.Scope, poolID, username string, uploadDelta, downloadDelta, connectionsDelta int64) error
}

type ConnectionStore interface {
	UpsertConnection(ctx context.Context, scope tenancy.Scope, poolID string, in ConnectionInput) error
	CloseConnection(ctx context.Context, scope tenancy.Scope, poolID, connectionID string, uploadBytes, downloadBytes int64, endedAt time.Time) error
}

// Store combines the ports used by one reconciler pass.
type Store interface {
	BindingStore
	ConfigStore
	PoolStore
	UsageStore
	ConnectionStore
}
