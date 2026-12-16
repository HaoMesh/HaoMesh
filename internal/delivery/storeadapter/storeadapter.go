// Package storeadapter wires delivery application services to PostgreSQL.
// Services consume narrow ports; only composition roots import this package.
package storeadapter

import (
	"context"

	"haomesh/internal/host"
	hoststore "haomesh/internal/host/storeadapter"
	"haomesh/internal/share"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Adapter struct {
	st *store.Store
}

func New(st *store.Store) *Adapter {
	return &Adapter{st: st}
}

// Delivery templates and shared route rules.
func (a *Adapter) GetByID(ctx context.Context, scope tenancy.Scope, id string) (store.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).GetByID(ctx, scope, id)
}

func (a *Adapter) Get(ctx context.Context, scope tenancy.Scope) (store.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).Get(ctx, scope)
}

func (a *Adapter) List(ctx context.Context, scope tenancy.Scope) ([]store.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).List(ctx, scope)
}

// ListByRuleSet loads the route rules bound to a specific rule set. It is the
// capability the template renderer probes for when a delivery template binds
// tpl.RouteRuleSetID.
func (a *Adapter) ListByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]store.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).ListByRuleSet(ctx, scope, ruleSetID)
}

// Host overrides.
func (a *Adapter) Effective(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error) {
	return host.NewService(hoststore.New(a.st)).Effective(ctx, scope, kind, scopeID)
}

func (a *Adapter) EffectiveResolvers(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error) {
	return host.NewService(hoststore.New(a.st)).EffectiveResolvers(ctx, scope, kind, scopeID)
}

var _ share.TemplateSource = (*Adapter)(nil)
var _ share.RouteRuleSource = (*Adapter)(nil)
var _ host.Resolver = (*Adapter)(nil)
