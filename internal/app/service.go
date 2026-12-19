// Package app holds thin application services used by HTTP handlers that
// predate the larger domain services. It keeps store repository construction
// out of handler files while exposing neutral DTOs.
package app

import (
	"context"

	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

type Service struct {
	st *store.Store
}

func New(st *store.Store) *Service { return &Service{st: st} }

// ---- Node groups ----

func (s *Service) ListNodeGroups(ctx context.Context, scope tenancy.Scope) ([]model.NodeGroup, error) {
	return store.NewNodeGroupRepository(s.st).List(ctx, scope)
}

func (s *Service) CreateNodeGroup(ctx context.Context, scope tenancy.Scope, in model.CreateNodeGroupInput) (*model.NodeGroup, error) {
	return store.NewNodeGroupRepository(s.st).Create(ctx, scope, in)
}

func (s *Service) UpdateNodeGroup(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateNodeGroupInput) (*model.NodeGroup, error) {
	return store.NewNodeGroupRepository(s.st).Update(ctx, scope, id, in)
}

func (s *Service) DeleteNodeGroup(ctx context.Context, scope tenancy.Scope, id string) error {
	return store.NewNodeGroupRepository(s.st).Delete(ctx, scope, id)
}

func (s *Service) ListNodeGroupMembers(ctx context.Context, scope tenancy.Scope, id string) ([]string, error) {
	return store.NewNodeGroupRepository(s.st).ListMemberIDs(ctx, scope, id)
}

func (s *Service) AddNodeGroupMembers(ctx context.Context, scope tenancy.Scope, id string, nodeIDs []string) (int, error) {
	return store.NewNodeGroupRepository(s.st).AddMembers(ctx, scope, id, nodeIDs)
}

func (s *Service) RemoveNodeGroupMembers(ctx context.Context, scope tenancy.Scope, id string, nodeIDs []string) (int, error) {
	return store.NewNodeGroupRepository(s.st).RemoveMembers(ctx, scope, id, nodeIDs)
}

// ---- Bulk node mutation ----

type BulkNodeMutateInput struct {
	NodeIDs           []string
	Delete            bool
	GroupID           string
	Visibility        *string
	TrustClass        *string
	Country           *string
	DialerProxyNodeID *string
	SourceID          string
}

func (s *Service) BulkMutateNodes(ctx context.Context, scope tenancy.Scope, in BulkNodeMutateInput) (int, error) {
	return store.NewNodeRepository(s.st).BulkMutate(ctx, scope, store.BulkNodeMutateInput{
		NodeIDs: in.NodeIDs, Delete: in.Delete, GroupID: in.GroupID,
		Visibility: in.Visibility, TrustClass: in.TrustClass, Country: in.Country,
		DialerProxyNodeID: in.DialerProxyNodeID, SourceID: in.SourceID,
	})
}

// ---- Share device allowlist ----

func (s *Service) ListShareDevices(ctx context.Context, scope tenancy.Scope, shareID string) ([]model.ShareDeviceBinding, error) {
	return store.NewShareDeviceRepository(s.st).List(ctx, scope, shareID)
}

func (s *Service) AddShareDevice(ctx context.Context, scope tenancy.Scope, shareID, deviceHash, label string) error {
	return store.NewShareDeviceRepository(s.st).Add(ctx, scope, shareID, deviceHash, label)
}

func (s *Service) DeleteShareDevice(ctx context.Context, scope tenancy.Scope, shareID, deviceHash string) error {
	return store.NewShareDeviceRepository(s.st).Delete(ctx, scope, shareID, deviceHash)
}

func (s *Service) ShareDeviceAllowed(ctx context.Context, scope tenancy.Scope, shareID, deviceHash string) (bool, error) {
	return store.NewShareDeviceRepository(s.st).DeviceAllowed(ctx, scope, shareID, deviceHash)
}

// ---- Tenant members ----

func (s *Service) ListMembers(ctx context.Context, scope tenancy.Scope) ([]model.Member, error) {
	return store.NewMemberAdminRepository(s.st).List(ctx, scope)
}

func (s *Service) CreateMember(ctx context.Context, scope tenancy.Scope, email, displayName, role, passwordHash string) (*model.Member, error) {
	return store.NewMemberAdminRepository(s.st).Create(ctx, scope, email, displayName, role, passwordHash)
}

func (s *Service) GetMember(ctx context.Context, scope tenancy.Scope, userID string) (*model.Member, error) {
	return store.NewMemberAdminRepository(s.st).Get(ctx, scope, userID)
}

func (s *Service) UpdateMember(ctx context.Context, scope tenancy.Scope, userID string, role, status *string) (*model.Member, error) {
	return store.NewMemberAdminRepository(s.st).Update(ctx, scope, userID, role, status)
}

func (s *Service) DeleteMember(ctx context.Context, scope tenancy.Scope, userID string) error {
	return store.NewMemberAdminRepository(s.st).Delete(ctx, scope, userID)
}
