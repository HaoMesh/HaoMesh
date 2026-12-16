// Package storeadapter implements the rules repository port on PostgreSQL.
package storeadapter

import (
	"context"

	"nodehub/internal/model"
	"nodehub/internal/rules"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

type Adapter struct {
	repo *store.TagRuleRepository
}

func New(st *store.Store) *Adapter {
	return &Adapter{repo: store.NewTagRuleRepository(st)}
}

func (a *Adapter) Create(ctx context.Context, scope tenancy.Scope, in rules.CreateRuleInput) (*rules.Rule, error) {
	return a.repo.Create(ctx, scope, in)
}

func (a *Adapter) List(ctx context.Context, scope tenancy.Scope) ([]rules.Rule, error) {
	return a.repo.List(ctx, scope)
}

func (a *Adapter) Get(ctx context.Context, scope tenancy.Scope, id string) (*rules.Rule, error) {
	return a.repo.Get(ctx, scope, id)
}

func (a *Adapter) Update(ctx context.Context, scope tenancy.Scope, id string, in rules.UpdateRuleInput) (*rules.Rule, error) {
	return a.repo.Update(ctx, scope, id, in)
}

func (a *Adapter) Reorder(ctx context.Context, scope tenancy.Scope, items []rules.RulePriority) ([]rules.Rule, error) {
	return a.repo.Reorder(ctx, scope, items)
}

func (a *Adapter) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return a.repo.Delete(ctx, scope, id)
}

func (a *Adapter) ListEnabled(ctx context.Context, scope tenancy.Scope) ([]rules.Rule, error) {
	return a.repo.ListEnabled(ctx, scope)
}

func (a *Adapter) UpsertByName(ctx context.Context, scope tenancy.Scope, in rules.CreateRuleInput) (*rules.Rule, bool, error) {
	return a.repo.UpsertByName(ctx, scope, in)
}

func (a *Adapter) WithTx(ctx context.Context, scope tenancy.Scope, fn func(rules.Transaction) error) error {
	return a.repo.WithTx(ctx, scope, func(tx *store.RuleTx) error {
		return fn(&transaction{tx: tx})
	})
}

type transaction struct {
	tx *store.RuleTx
}

func (t *transaction) DeleteRuleOriginTags(ctx context.Context) ([]string, error) {
	return t.tx.DeleteRuleOriginTags(ctx)
}

func (t *transaction) MatchNodes(ctx context.Context, condition string) ([]string, error) {
	return t.tx.MatchNodes(ctx, condition)
}

func (t *transaction) AddRuleTags(ctx context.Context, nodeIDs []string, add []model.TagKey) (int, error) {
	return t.tx.AddRuleTags(ctx, nodeIDs, add)
}

func (t *transaction) RemoveRuleTags(ctx context.Context, nodeIDs []string, remove []model.TagKey) (int, error) {
	return t.tx.RemoveRuleTags(ctx, nodeIDs, remove)
}

func (t *transaction) RecalcTagKeys(ctx context.Context, nodeIDs []string) error {
	return t.tx.RecalcTagKeys(ctx, nodeIDs)
}

var _ rules.Repository = (*Adapter)(nil)
