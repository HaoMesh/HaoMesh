package ingest

import (
	"context"
	"net/http"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// Store is the persistence port used by the ingest service.
// NodeFetcher downloads a URL through one tenant node. It is optional; sources
// without a proxy node keep using the direct SSRF-guarded client.
type NodeFetcher interface {
	FetchViaNode(ctx context.Context, scope tenancy.Scope, nodeID, rawURL string, headers map[string]string, limit int64) (*http.Response, error)
}

type Store interface {
	GetSource(ctx context.Context, scope tenancy.Scope, id string) (*model.Source, error)
	UpdateFetchState(ctx context.Context, scope tenancy.Scope, id string, st model.FetchState) error
	CreateSnapshot(ctx context.Context, scope tenancy.Scope, snap model.Snapshot) (*model.Snapshot, error)
	UpdateSnapshotResult(ctx context.Context, scope tenancy.Scope, id, status string, entryCount, errorCount int) error
	Apply(ctx context.Context, scope tenancy.Scope, sourceID, snapshotID string, nodes []model.NodeInput, sightings []model.SightingInput, ingestErrors []model.IngestErrorInput) (model.IngestResult, error)
	ApplySystemTagsForNodes(ctx context.Context, scope tenancy.Scope, sourceID string, nodeIDs []string) error
	SetNodeCountriesIfEmpty(ctx context.Context, scope tenancy.Scope, updates []model.NodeCountry) (int, error)
	ListNodesMissingCountry(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]model.NodeName, error)
	RequeueProbeSchedules(ctx context.Context, scope tenancy.Scope, nodeIDs []string) (int, error)
}
