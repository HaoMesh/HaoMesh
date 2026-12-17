// Package gatewayadmin is the application service for gateway runtime state.
package gatewayadmin

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type Repository interface {
	CreateConfigVersion(ctx context.Context, scope tenancy.Scope, in model.CreateConfigVersionInput) (*model.ConfigVersion, error)
	GetConfigVersion(ctx context.Context, scope tenancy.Scope, id string) (*model.ConfigVersion, error)
	RollbackCandidate(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, engine string) (*model.ConfigVersion, error)
	GetRuntimeBinding(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, runtimeType string) (*model.RuntimeBinding, error)
	RequestRuntimeAction(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, action, versionID string) (*model.RuntimeBinding, error)
	ApplyRuntimePlan(ctx context.Context, scope tenancy.Scope, inputs []model.RuntimePlanInput) ([]model.RuntimePlanResult, error)
	DeleteResourceState(ctx context.Context, scope tenancy.Scope, resourceType, resourceID string) error
	ListRuntimeEvents(ctx context.Context, scope tenancy.Scope, resourceType, resourceID string, limit int) ([]model.RuntimeEvent, error)
	ListRuntimeBindingsByResource(ctx context.Context, scope tenancy.Scope, resourceType, runtimeType string) (map[string]model.RuntimeBinding, error)
}

type PoolSource interface {
	Get(ctx context.Context, scope tenancy.Scope, id string) (*model.Pool, error)
	List(ctx context.Context, scope tenancy.Scope) ([]model.Pool, error)
}

type ChainSource interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.Chain, error)
}

type RuleSource interface {
	ListEnabled(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error)
	ListEnabledByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error)
}

type Service struct {
	repo   Repository
	pools  PoolSource
	chains ChainSource
	rules  RuleSource
}

func NewService(repo Repository, pools PoolSource, chains ChainSource, rules RuleSource) *Service {
	return &Service{repo: repo, pools: pools, chains: chains, rules: rules}
}

func (s *Service) CreateConfigVersion(ctx context.Context, scope tenancy.Scope, in model.CreateConfigVersionInput) (*model.ConfigVersion, error) {
	return s.repo.CreateConfigVersion(ctx, scope, in)
}
func (s *Service) GetConfigVersion(ctx context.Context, scope tenancy.Scope, id string) (*model.ConfigVersion, error) {
	return s.repo.GetConfigVersion(ctx, scope, id)
}
func (s *Service) RollbackCandidate(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, engine string) (*model.ConfigVersion, error) {
	return s.repo.RollbackCandidate(ctx, scope, resourceType, resourceID, engine)
}
func (s *Service) GetRuntimeBinding(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, runtimeType string) (*model.RuntimeBinding, error) {
	return s.repo.GetRuntimeBinding(ctx, scope, resourceType, resourceID, runtimeType)
}
func (s *Service) ListRuntimeBindingsByResource(ctx context.Context, scope tenancy.Scope, resourceType, runtimeType string) (map[string]model.RuntimeBinding, error) {
	return s.repo.ListRuntimeBindingsByResource(ctx, scope, resourceType, runtimeType)
}
func (s *Service) RequestRuntimeAction(ctx context.Context, scope tenancy.Scope, resourceType, resourceID, action, versionID string) (*model.RuntimeBinding, error) {
	return s.repo.RequestRuntimeAction(ctx, scope, resourceType, resourceID, action, versionID)
}
func (s *Service) ApplyRuntimePlan(ctx context.Context, scope tenancy.Scope, inputs []model.RuntimePlanInput) ([]model.RuntimePlanResult, error) {
	return s.repo.ApplyRuntimePlan(ctx, scope, inputs)
}
func (s *Service) DeleteResourceState(ctx context.Context, scope tenancy.Scope, resourceType, resourceID string) error {
	return s.repo.DeleteResourceState(ctx, scope, resourceType, resourceID)
}
func (s *Service) ListRuntimeEvents(ctx context.Context, scope tenancy.Scope, resourceType, resourceID string, limit int) ([]model.RuntimeEvent, error) {
	return s.repo.ListRuntimeEvents(ctx, scope, resourceType, resourceID, limit)
}

func (s *Service) GetPool(ctx context.Context, scope tenancy.Scope, id string) (*model.Pool, error) {
	return s.pools.Get(ctx, scope, id)
}
func (s *Service) ListPools(ctx context.Context, scope tenancy.Scope) ([]model.Pool, error) {
	return s.pools.List(ctx, scope)
}
func (s *Service) ListChains(ctx context.Context, scope tenancy.Scope) ([]model.Chain, error) {
	return s.chains.List(ctx, scope)
}
func (s *Service) ListEnabledRules(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error) {
	return s.rules.ListEnabled(ctx, scope)
}

// ListEnabledRulesByRuleSet returns enabled rules bound to the given rule set.
// An empty ruleSetID delegates to the store, which falls back to the default rule set.
func (s *Service) ListEnabledRulesByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error) {
	return s.rules.ListEnabledByRuleSet(ctx, scope, ruleSetID)
}
