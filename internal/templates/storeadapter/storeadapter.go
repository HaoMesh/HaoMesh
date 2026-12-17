package storeadapter

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/templates"
	"haomesh/internal/tenancy"
)

type Adapter struct{ st *store.Store }

func New(st *store.Store) *Adapter { return &Adapter{st: st} }

func (a *Adapter) List(ctx context.Context, scope tenancy.Scope) ([]model.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).List(ctx, scope)
}
func (a *Adapter) Get(ctx context.Context, scope tenancy.Scope) (model.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).Get(ctx, scope)
}
func (a *Adapter) Create(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).Create(ctx, scope, in)
}
func (a *Adapter) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).Update(ctx, scope, id, in)
}
func (a *Adapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewDeliveryTemplateRepository(a.st).Delete(ctx, scope, id)
}
func (a *Adapter) Upsert(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).Upsert(ctx, scope, in)
}
func (a *Adapter) UpsertByName(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, bool, error) {
	return store.NewDeliveryTemplateRepository(a.st).UpsertByName(ctx, scope, in)
}

func (a *Adapter) CountStored(ctx context.Context, scope tenancy.Scope) (int, error) {
	return store.NewDeliveryTemplateRepository(a.st).CountStored(ctx, scope)
}

var _ templates.Repository = (*Adapter)(nil)
