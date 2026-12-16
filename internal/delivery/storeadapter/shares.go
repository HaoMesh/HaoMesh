package storeadapter

import (
	"context"
	"time"

	"haomesh/internal/share"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

// ShareAdapter implements the share records/node-set port.
type ShareAdapter struct {
	st *store.Store
}

func NewShare(st *store.Store) *ShareAdapter {
	return &ShareAdapter{st: st}
}

func (a *ShareAdapter) Create(ctx context.Context, scope tenancy.Scope, in store.CreateShareInput) (*store.Share, error) {
	return store.NewShareRepository(a.st).Create(ctx, scope, in)
}

func (a *ShareAdapter) List(ctx context.Context, scope tenancy.Scope) ([]store.Share, error) {
	return store.NewShareRepository(a.st).List(ctx, scope)
}

func (a *ShareAdapter) Get(ctx context.Context, scope tenancy.Scope, id string) (*store.Share, error) {
	return store.NewShareRepository(a.st).Get(ctx, scope, id)
}

func (a *ShareAdapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewShareRepository(a.st).Delete(ctx, scope, id)
}

func (a *ShareAdapter) Revoke(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewShareRepository(a.st).Revoke(ctx, scope, id)
}

func (a *ShareAdapter) Update(ctx context.Context, scope tenancy.Scope, id string, in store.UpdateShareInput) (*store.Share, error) {
	return store.NewShareRepository(a.st).Update(ctx, scope, id, in)
}

func (a *ShareAdapter) RotateToken(ctx context.Context, scope tenancy.Scope, id, hash, prefix string) (*store.Share, error) {
	return store.NewShareRepository(a.st).RotateToken(ctx, scope, id, hash, prefix)
}

func (a *ShareAdapter) ShareNodes(ctx context.Context, scope tenancy.Scope, expression string, maxNodes int, allowPaid bool) ([]store.ProbeNode, error) {
	return store.NewShareRepository(a.st).ShareNodes(ctx, scope, expression, maxNodes, allowPaid)
}

func (a *ShareAdapter) ShareNodesForShare(ctx context.Context, scope tenancy.Scope, sh *store.Share) ([]store.ProbeNode, error) {
	return store.NewShareRepository(a.st).ShareNodesForShare(ctx, scope, sh)
}

func (a *ShareAdapter) ResolveToken(ctx context.Context, tokenHash string) (*store.Share, error) {
	return store.NewShareRepository(a.st).ResolveToken(ctx, tokenHash)
}
func (a *ShareAdapter) CountDistinctDevices(ctx context.Context, scope tenancy.Scope, shareID string, window time.Duration, candidate ...string) (int, error) {
	return store.NewShareRepository(a.st).CountDistinctDevices(ctx, scope, shareID, window, candidate...)
}
func (a *ShareAdapter) CountDistinctDevicesByShare(ctx context.Context, scope tenancy.Scope, shareIDs []string, window time.Duration) (map[string]int, error) {
	return store.NewShareRepository(a.st).CountDistinctDevicesByShare(ctx, scope, shareIDs, window)
}
func (a *ShareAdapter) ListAccesses(ctx context.Context, scope tenancy.Scope, shareID string, limit int) ([]store.ShareAccess, error) {
	return store.NewShareRepository(a.st).ListAccesses(ctx, scope, shareID, limit)
}
func (a *ShareAdapter) RecordAccess(ctx context.Context, scope tenancy.Scope, shareID string, access store.ShareAccess) error {
	return store.NewShareRepository(a.st).RecordAccess(ctx, scope, shareID, access)
}

func (a *ShareAdapter) GetChain(ctx context.Context, scope tenancy.Scope, id string) (*store.Chain, error) {
	return store.NewChainRepository(a.st).Get(ctx, scope, id)
}

var _ share.ShareStore = (*ShareAdapter)(nil)
