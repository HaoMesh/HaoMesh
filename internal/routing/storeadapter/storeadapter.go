// Package storeadapter wires the routing tester to the store repository.
package storeadapter

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/routing"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Adapter struct {
	st *store.Store
}

func New(st *store.Store) *Adapter {
	return &Adapter{st: st}
}

func (a *Adapter) ListEnabled(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).ListEnabled(ctx, scope)
}

func (a *Adapter) List(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).List(ctx, scope)
}

func (a *Adapter) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).Get(ctx, scope, id)
}

func (a *Adapter) Create(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleInput) (*model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).Create(ctx, scope, in)
}

func (a *Adapter) CreateBatch(ctx context.Context, scope tenancy.Scope, in []model.CreateRouteRuleInput) (int, error) {
	return store.NewRouteRuleRepository(a.st).CreateBatch(ctx, scope, in)
}

func (a *Adapter) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateRouteRuleInput) (*model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).Update(ctx, scope, id, in)
}

func (a *Adapter) Reorder(ctx context.Context, scope tenancy.Scope, items []model.RouteRulePriority) ([]model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).Reorder(ctx, scope, items)
}

func (a *Adapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewRouteRuleRepository(a.st).Delete(ctx, scope, id)
}

var _ routing.RuleSource = (*Adapter)(nil)
var _ routing.RecordStore = (*Adapter)(nil)

func (a *Adapter) UpsertByName(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleInput) (*model.RouteRule, bool, error) {
	return store.NewRouteRuleRepository(a.st).UpsertByName(ctx, scope, in)
}

func (a *Adapter) ListByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).ListByRuleSet(ctx, scope, ruleSetID)
}

func (a *Adapter) ListEnabledByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).ListEnabledByRuleSet(ctx, scope, ruleSetID)
}

func (a *Adapter) ListRuleSets(ctx context.Context, scope tenancy.Scope) ([]model.RouteRuleSet, error) {
	return store.NewRouteRuleRepository(a.st).ListRuleSets(ctx, scope)
}

func (a *Adapter) GetRuleSet(ctx context.Context, scope tenancy.Scope, id string) (*model.RouteRuleSet, error) {
	return store.NewRouteRuleRepository(a.st).GetRuleSet(ctx, scope, id)
}

func (a *Adapter) CreateRuleSet(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleSetInput) (*model.RouteRuleSet, error) {
	return store.NewRouteRuleRepository(a.st).CreateRuleSet(ctx, scope, in)
}

func (a *Adapter) UpdateRuleSet(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateRouteRuleSetInput) (*model.RouteRuleSet, error) {
	return store.NewRouteRuleRepository(a.st).UpdateRuleSet(ctx, scope, id, in)
}

func (a *Adapter) DeleteRuleSet(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewRouteRuleRepository(a.st).DeleteRuleSet(ctx, scope, id)
}

var _ routing.RecordStore = (*Adapter)(nil)
