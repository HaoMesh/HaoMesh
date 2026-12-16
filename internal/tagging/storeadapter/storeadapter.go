// Package storeadapter implements the tagging repository port on PostgreSQL.
package storeadapter

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/tagging"
	"haomesh/internal/tenancy"
)

type Adapter struct {
	tags  *store.TagRepository
	rules *store.TagRuleRepository
}

func New(st *store.Store) *Adapter {
	return &Adapter{
		tags:  store.NewTagRepository(st),
		rules: store.NewTagRuleRepository(st),
	}
}

func (a *Adapter) ListUsage(ctx context.Context, scope tenancy.Scope) ([]model.TagUsage, error) {
	return a.tags.ListUsage(ctx, scope)
}

func (a *Adapter) CountryCounts(ctx context.Context, scope tenancy.Scope) (map[string]int, error) {
	return a.tags.CountryCounts(ctx, scope)
}

func (a *Adapter) CountMatching(ctx context.Context, scope tenancy.Scope, condition string) (int, error) {
	return a.rules.CountMatchingNodes(ctx, scope, condition)
}

func (a *Adapter) ListEnabledRules(ctx context.Context, scope tenancy.Scope) ([]model.TagRule, error) {
	return a.rules.ListEnabled(ctx, scope)
}

var _ tagging.Repository = (*Adapter)(nil)
