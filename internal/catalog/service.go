// Package catalog is the application service for sources, nodes and ingest errors.
package catalog

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type Repository interface {
	ListSources(ctx context.Context, scope tenancy.Scope) ([]model.Source, error)
	CreateSource(ctx context.Context, scope tenancy.Scope, source model.Source) (*model.Source, error)
	GetSource(ctx context.Context, scope tenancy.Scope, id string) (*model.Source, error)
	UpdateSource(ctx context.Context, scope tenancy.Scope, id string, in model.SourceUpdate) (*model.Source, error)
	DeleteSource(ctx context.Context, scope tenancy.Scope, id string) (int64, error)
	ApplyManualTags(ctx context.Context, scope tenancy.Scope, nodeID string, add, remove []model.TagKey) error
	ApplyManualTagsBulk(ctx context.Context, scope tenancy.Scope, nodeIDs []string, add, remove []model.TagKey) error
	SearchNodes(ctx context.Context, scope tenancy.Scope, in model.NodeSearchInput) (model.NodeSearchResult, error)
	NodeStats(ctx context.Context, scope tenancy.Scope, q string) (model.NodeStats, error)
	NodeFacets(ctx context.Context, scope tenancy.Scope, q string) (model.NodeFacets, error)
	NodeGroups(ctx context.Context, scope tenancy.Scope, q string, groupBy model.NodeGroupKey) (model.NodeGroups, error)
	GetNode(ctx context.Context, scope tenancy.Scope, id string) (*model.Node, error)
	UpdateNode(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateNodeInput) (*model.Node, error)
	SetNodeEnabledBulk(ctx context.Context, scope tenancy.Scope, ids []string, enabled bool) (int, error)
	ListIngestErrors(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]model.IngestError, error)
}

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) ListSources(ctx context.Context, scope tenancy.Scope) ([]model.Source, error) {
	return s.repo.ListSources(ctx, scope)
}
func (s *Service) CreateSource(ctx context.Context, scope tenancy.Scope, source model.Source) (*model.Source, error) {
	return s.repo.CreateSource(ctx, scope, source)
}
func (s *Service) GetSource(ctx context.Context, scope tenancy.Scope, id string) (*model.Source, error) {
	return s.repo.GetSource(ctx, scope, id)
}
func (s *Service) UpdateSource(ctx context.Context, scope tenancy.Scope, id string, in model.SourceUpdate) (*model.Source, error) {
	return s.repo.UpdateSource(ctx, scope, id, in)
}
func (s *Service) DeleteSource(ctx context.Context, scope tenancy.Scope, id string) (int64, error) {
	return s.repo.DeleteSource(ctx, scope, id)
}
func (s *Service) ApplyManualTags(ctx context.Context, scope tenancy.Scope, nodeID string, add, remove []model.TagKey) error {
	return s.repo.ApplyManualTags(ctx, scope, nodeID, add, remove)
}
func (s *Service) ApplyManualTagsBulk(ctx context.Context, scope tenancy.Scope, nodeIDs []string, add, remove []model.TagKey) error {
	return s.repo.ApplyManualTagsBulk(ctx, scope, nodeIDs, add, remove)
}
func (s *Service) SearchNodes(ctx context.Context, scope tenancy.Scope, in model.NodeSearchInput) (model.NodeSearchResult, error) {
	return s.repo.SearchNodes(ctx, scope, in)
}
func (s *Service) NodeStats(ctx context.Context, scope tenancy.Scope, q string) (model.NodeStats, error) {
	return s.repo.NodeStats(ctx, scope, q)
}
func (s *Service) NodeFacets(ctx context.Context, scope tenancy.Scope, q string) (model.NodeFacets, error) {
	return s.repo.NodeFacets(ctx, scope, q)
}
func (s *Service) NodeGroups(ctx context.Context, scope tenancy.Scope, q string, groupBy model.NodeGroupKey) (model.NodeGroups, error) {
	return s.repo.NodeGroups(ctx, scope, q, groupBy)
}
func (s *Service) GetNode(ctx context.Context, scope tenancy.Scope, id string) (*model.Node, error) {
	return s.repo.GetNode(ctx, scope, id)
}
func (s *Service) UpdateNode(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateNodeInput) (*model.Node, error) {
	return s.repo.UpdateNode(ctx, scope, id, in)
}
func (s *Service) SetNodeEnabledBulk(ctx context.Context, scope tenancy.Scope, ids []string, enabled bool) (int, error) {
	return s.repo.SetNodeEnabledBulk(ctx, scope, ids, enabled)
}
func (s *Service) ListIngestErrors(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]model.IngestError, error) {
	return s.repo.ListIngestErrors(ctx, scope, sourceID, limit)
}
