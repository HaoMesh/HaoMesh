// Package storeadapter implements the host repository port on PostgreSQL.
package storeadapter

import (
	"context"

	"nodehub/internal/host"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

type Adapter struct {
	st *store.Store
}

func New(st *store.Store) *Adapter {
	return &Adapter{st: st}
}

func (a *Adapter) Create(ctx context.Context, scope tenancy.Scope, in store.CreateHostInput) (*store.HostEntry, error) {
	return store.NewHostRepository(a.st).Create(ctx, scope, in)
}

func (a *Adapter) Update(ctx context.Context, scope tenancy.Scope, id string, in store.UpdateHostInput) (*store.HostEntry, error) {
	return store.NewHostRepository(a.st).Update(ctx, scope, id, in)
}

func (a *Adapter) List(ctx context.Context, scope tenancy.Scope) ([]store.HostEntry, error) {
	return store.NewHostRepository(a.st).List(ctx, scope)
}

func (a *Adapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewHostRepository(a.st).Delete(ctx, scope, id)
}

func (a *Adapter) EffectiveHosts(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error) {
	return store.NewHostRepository(a.st).EffectiveHosts(ctx, scope, kind, scopeID)
}

func (a *Adapter) EffectiveResolvers(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error) {
	return store.NewHostRepository(a.st).EffectiveResolvers(ctx, scope, kind, scopeID)
}

var _ host.Repository = (*Adapter)(nil)

func (a *Adapter) UpsertGlobalByHostname(ctx context.Context, scope tenancy.Scope, in store.CreateHostInput) (*store.HostEntry, bool, error) {
	return store.NewHostRepository(a.st).UpsertGlobalByHostname(ctx, scope, in)
}

var _ host.Repository = (*Adapter)(nil)
