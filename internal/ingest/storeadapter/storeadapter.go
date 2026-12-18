// Package storeadapter implements the ingest store port and production source
// lister on PostgreSQL.
package storeadapter

import (
	"context"

	"haomesh/internal/ingest"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Adapter struct{ st *store.Store }

func New(st *store.Store) *Adapter { return &Adapter{st: st} }

func (a *Adapter) GetSource(ctx context.Context, scope tenancy.Scope, id string) (*store.Source, error) {
	return store.NewSourceRepository(a.st).Get(ctx, scope, id)
}
func (a *Adapter) UpdateFetchState(ctx context.Context, scope tenancy.Scope, id string, st store.FetchState) error {
	return store.NewSourceRepository(a.st).UpdateFetchState(ctx, scope, id, st)
}
func (a *Adapter) CreateSnapshot(ctx context.Context, scope tenancy.Scope, snap store.Snapshot) (*store.Snapshot, error) {
	return store.NewSnapshotRepository(a.st).Create(ctx, scope, snap)
}
func (a *Adapter) UpdateSnapshotResult(ctx context.Context, scope tenancy.Scope, id, status string, entryCount, errorCount int) error {
	return store.NewSnapshotRepository(a.st).UpdateResult(ctx, scope, id, status, entryCount, errorCount)
}
func (a *Adapter) Apply(ctx context.Context, scope tenancy.Scope, sourceID, snapshotID string, nodes []store.NodeInput, sightings []store.SightingInput, ingestErrors []store.IngestErrorInput) (store.IngestResult, error) {
	return store.NewIngestRepository(a.st).Apply(ctx, scope, sourceID, snapshotID, nodes, sightings, ingestErrors)
}
func (a *Adapter) ApplySystemTagsForNodes(ctx context.Context, scope tenancy.Scope, sourceID string, nodeIDs []string) error {
	return store.NewTagRepository(a.st).ApplySystemTagsForNodes(ctx, scope, sourceID, nodeIDs)
}
func (a *Adapter) SetNodeCountriesIfEmpty(ctx context.Context, scope tenancy.Scope, updates []store.NodeCountry) (int, error) {
	return store.NewSourceRepository(a.st).SetNodeCountriesIfEmpty(ctx, scope, updates)
}
func (a *Adapter) ListNodesMissingCountry(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]store.NodeName, error) {
	return store.NewSourceRepository(a.st).ListNodesMissingCountry(ctx, scope, sourceID, limit)
}
func (a *Adapter) RequeueProbeSchedules(ctx context.Context, scope tenancy.Scope, nodeIDs []string) (int, error) {
	return store.NewProbeRepository(a.st).RequeueProbeSchedules(ctx, scope, nodeIDs)
}

type SourceLister struct{ st *store.Store }

func NewSourceLister(st *store.Store) *SourceLister { return &SourceLister{st: st} }

func (l *SourceLister) ListEnabledSources(ctx context.Context) ([]ingest.DueSource, error) {
	tenants, err := store.NewTenantRepository(l.st).ListActive(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ingest.DueSource, 0)
	for _, tenant := range tenants {
		scope := tenancy.Scope{TenantID: tenant.ID}
		sources, err := store.NewSourceRepository(l.st).List(ctx, scope)
		if err != nil {
			continue
		}
		for _, source := range sources {
			if !source.Enabled || source.ArchivedAt != nil || source.URL == "" {
				continue
			}
			out = append(out, ingest.DueSource{
				ID:                  source.ID,
				TenantID:            tenant.ID,
				URL:                 source.URL,
				Enabled:             source.Enabled,
				ScheduleDisabled:    !source.ScheduleEnabled,
				RefreshIntervalSec:  source.RefreshIntervalSec,
				RefreshCron:         source.RefreshCron,
				LastFetchAt:         source.LastFetchAt,
				LastSuccessAt:       source.LastSuccessAt,
				ConsecutiveFailures: source.ConsecutiveFailures,
			})
		}
	}
	return out, nil
}

var _ ingest.Store = (*Adapter)(nil)
var _ ingest.SourceLister = (*SourceLister)(nil)
