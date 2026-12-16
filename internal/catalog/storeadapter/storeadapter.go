package storeadapter

import (
	"context"

	"haomesh/internal/catalog"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Adapter struct{ st *store.Store }

func New(st *store.Store) *Adapter { return &Adapter{st: st} }

func (a *Adapter) ListSources(ctx context.Context, scope tenancy.Scope) ([]store.Source, error) {
	return store.NewSourceRepository(a.st).List(ctx, scope)
}
func (a *Adapter) CreateSource(ctx context.Context, scope tenancy.Scope, source store.Source) (*store.Source, error) {
	return store.NewSourceRepository(a.st).Create(ctx, scope, source)
}
func (a *Adapter) GetSource(ctx context.Context, scope tenancy.Scope, id string) (*store.Source, error) {
	return store.NewSourceRepository(a.st).Get(ctx, scope, id)
}
func (a *Adapter) UpdateSource(ctx context.Context, scope tenancy.Scope, id string, in store.SourceUpdate) (*store.Source, error) {
	return store.NewSourceRepository(a.st).Update(ctx, scope, id, in)
}
func (a *Adapter) DeleteSource(ctx context.Context, scope tenancy.Scope, id string) (int64, error) {
	return store.NewSourceRepository(a.st).Delete(ctx, scope, id)
}
func (a *Adapter) ApplyManualTags(ctx context.Context, scope tenancy.Scope, nodeID string, add, remove []store.TagKey) error {
	return store.NewTagRepository(a.st).ApplyManualTags(ctx, scope, nodeID, add, remove)
}
func (a *Adapter) ApplyManualTagsBulk(ctx context.Context, scope tenancy.Scope, nodeIDs []string, add, remove []store.TagKey) error {
	return store.NewTagRepository(a.st).ApplyManualTagsBulk(ctx, scope, nodeIDs, add, remove)
}
func (a *Adapter) SearchNodes(ctx context.Context, scope tenancy.Scope, in store.NodeSearchInput) (store.NodeSearchResult, error) {
	return store.NewNodeRepository(a.st).SearchPage(ctx, scope, in)
}
func (a *Adapter) NodeStats(ctx context.Context, scope tenancy.Scope, q string) (store.NodeStats, error) {
	return store.NewNodeRepository(a.st).Stats(ctx, scope, q)
}
func (a *Adapter) NodeFacets(ctx context.Context, scope tenancy.Scope, q string) (store.NodeFacets, error) {
	return store.NewNodeRepository(a.st).Facets(ctx, scope, q)
}
func (a *Adapter) NodeGroups(ctx context.Context, scope tenancy.Scope, q string, groupBy store.NodeGroupKey) (store.NodeGroups, error) {
	return store.NewNodeRepository(a.st).GroupNodes(ctx, scope, q, groupBy)
}
func (a *Adapter) GetNode(ctx context.Context, scope tenancy.Scope, id string) (*store.Node, error) {
	return store.NewNodeRepository(a.st).GetByID(ctx, scope, id)
}
func (a *Adapter) UpdateNode(ctx context.Context, scope tenancy.Scope, id string, in store.UpdateNodeInput) (*store.Node, error) {
	return store.NewNodeRepository(a.st).Update(ctx, scope, id, in)
}
func (a *Adapter) SetNodeEnabledBulk(ctx context.Context, scope tenancy.Scope, ids []string, enabled bool) (int, error) {
	return store.NewNodeRepository(a.st).SetEnabledBulk(ctx, scope, ids, enabled)
}
func (a *Adapter) ListIngestErrors(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]store.IngestError, error) {
	return store.NewIngestErrorRepository(a.st).List(ctx, scope, sourceID, limit)
}

var _ catalog.Repository = (*Adapter)(nil)
