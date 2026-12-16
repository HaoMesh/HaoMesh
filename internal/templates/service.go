// Package templates manages tenant delivery templates through a repository port.
package templates

import (
	"context"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

type Repository interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.DeliveryTemplate, error)
	Get(ctx context.Context, scope tenancy.Scope) (model.DeliveryTemplate, error)
	Create(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	Upsert(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error)
	UpsertByName(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, bool, error)
}

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]model.DeliveryTemplate, error) {
	return s.repo.List(ctx, scope)
}
func (s *Service) Get(ctx context.Context, scope tenancy.Scope) (model.DeliveryTemplate, error) {
	return s.repo.Get(ctx, scope)
}

func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error) {
	return s.repo.Create(ctx, scope, in)
}

func (s *Service) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error) {
	return s.repo.Update(ctx, scope, id, in)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return s.repo.Delete(ctx, scope, id)
}

func (s *Service) Upsert(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, error) {
	return s.repo.Upsert(ctx, scope, in)
}
func (s *Service) UpsertByName(ctx context.Context, scope tenancy.Scope, in model.UpsertDeliveryTemplateInput) (model.DeliveryTemplate, bool, error) {
	return s.repo.UpsertByName(ctx, scope, in)
}
