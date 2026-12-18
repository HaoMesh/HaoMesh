package store

import (
	"context"
	"errors"
	"fmt"

	"haomesh/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NodeGroupRepository stores manual node groups and their membership.
type NodeGroupRepository struct {
	store *Store
}

func NewNodeGroupRepository(s *Store) *NodeGroupRepository {
	return &NodeGroupRepository{store: s}
}

func (r *NodeGroupRepository) List(ctx context.Context, scope TenantScope) ([]model.NodeGroup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT g.id::text, g.name, g.color, g.sort_order, count(m.node_id)::int, g.created_at, g.updated_at
		 FROM node_groups g
		 LEFT JOIN node_group_members m ON m.tenant_id=g.tenant_id AND m.group_id=g.id
		 WHERE g.tenant_id=$1
		 GROUP BY g.id
		 ORDER BY g.sort_order ASC, lower(g.name) ASC`, scope.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list node groups: %w", err)
	}
	defer rows.Close()
	out := make([]model.NodeGroup, 0)
	for rows.Next() {
		var g model.NodeGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Color, &g.SortOrder, &g.NodeCount, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *NodeGroupRepository) Create(ctx context.Context, scope TenantScope, in model.CreateNodeGroupInput) (*model.NodeGroup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name, err := model.ValidateNodeGroupName(in.Name)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", model.ErrInvalidNodeGroup, err)
	}
	id := uuid.NewString()
	_, err = r.store.pool.Exec(ctx,
		`INSERT INTO node_groups (id, tenant_id, name, color, sort_order) VALUES ($1,$2,$3,$4,$5)`,
		id, scope.TenantID, name, model.ValidateNodeGroupColor(in.Color), in.SortOrder)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, model.ErrNodeGroupNameTaken
		}
		return nil, fmt.Errorf("create node group: %w", err)
	}
	return r.Get(ctx, scope, id)
}

func (r *NodeGroupRepository) Get(ctx context.Context, scope TenantScope, id string) (*model.NodeGroup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	groupID, err := parseUUID("node group id", id)
	if err != nil {
		return nil, ErrNotFound
	}
	var g model.NodeGroup
	err = r.store.pool.QueryRow(ctx,
		`SELECT g.id::text, g.name, g.color, g.sort_order, count(m.node_id)::int, g.created_at, g.updated_at
		 FROM node_groups g
		 LEFT JOIN node_group_members m ON m.tenant_id=g.tenant_id AND m.group_id=g.id
		 WHERE g.tenant_id=$1 AND g.id=$2
		 GROUP BY g.id`, scope.TenantID, groupID).
		Scan(&g.ID, &g.Name, &g.Color, &g.SortOrder, &g.NodeCount, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get node group: %w", err)
	}
	return &g, nil
}

func (r *NodeGroupRepository) Update(ctx context.Context, scope TenantScope, id string, in model.UpdateNodeGroupInput) (*model.NodeGroup, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	groupID, err := parseUUID("node group id", id)
	if err != nil {
		return nil, ErrNotFound
	}
	current, err := r.Get(ctx, scope, groupID)
	if err != nil {
		return nil, err
	}
	name := current.Name
	if in.Name != nil {
		name, err = model.ValidateNodeGroupName(*in.Name)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", model.ErrInvalidNodeGroup, err)
		}
	}
	color := current.Color
	if in.Color != nil {
		color = model.ValidateNodeGroupColor(*in.Color)
	}
	sortOrder := current.SortOrder
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	if _, err := r.store.pool.Exec(ctx,
		`UPDATE node_groups SET name=$3, color=$4, sort_order=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, groupID, name, color, sortOrder); err != nil {
		if isUniqueViolation(err) {
			return nil, model.ErrNodeGroupNameTaken
		}
		return nil, fmt.Errorf("update node group: %w", err)
	}
	return r.Get(ctx, scope, groupID)
}

func (r *NodeGroupRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	groupID, err := parseUUID("node group id", id)
	if err != nil {
		return ErrNotFound
	}
	tag, err := r.store.pool.Exec(ctx, `DELETE FROM node_groups WHERE tenant_id=$1 AND id=$2`, scope.TenantID, groupID)
	if err != nil {
		return fmt.Errorf("delete node group: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AddMembers adds nodes to a group. Unknown or cross-tenant nodes are ignored;
// existing memberships stay unchanged (idempotent).
func (r *NodeGroupRepository) AddMembers(ctx context.Context, scope TenantScope, groupID string, nodeIDs []string) (int, error) {
	return r.mutateMembers(ctx, scope, groupID, nodeIDs, true)
}

func (r *NodeGroupRepository) RemoveMembers(ctx context.Context, scope TenantScope, groupID string, nodeIDs []string) (int, error) {
	return r.mutateMembers(ctx, scope, groupID, nodeIDs, false)
}

func (r *NodeGroupRepository) mutateMembers(ctx context.Context, scope TenantScope, groupID string, nodeIDs []string, add bool) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	group, err := parseUUID("node group id", groupID)
	if err != nil {
		return 0, ErrNotFound
	}
	clean := make([]string, 0, len(nodeIDs))
	seen := map[string]bool{}
	for _, raw := range nodeIDs {
		id, err := parseUUID("node id", raw)
		if err != nil {
			return 0, fmt.Errorf("invalid node id: %w", err)
		}
		if !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return 0, nil
	}
	var tag pgconnCommandTag
	if add {
		tag, err = r.store.pool.Exec(ctx,
			`INSERT INTO node_group_members (tenant_id, group_id, node_id)
			 SELECT $1, $2, n.id FROM nodes n WHERE n.tenant_id=$1 AND n.id = ANY($3::uuid[])
			 ON CONFLICT (group_id, node_id) DO NOTHING`,
			scope.TenantID, group, clean)
	} else {
		tag, err = r.store.pool.Exec(ctx,
			`DELETE FROM node_group_members WHERE tenant_id=$1 AND group_id=$2 AND node_id = ANY($3::uuid[])`,
			scope.TenantID, group, clean)
	}
	if err != nil {
		return 0, fmt.Errorf("mutate node group members: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// ListMemberIDs returns group members in insertion order.
func (r *NodeGroupRepository) ListMemberIDs(ctx context.Context, scope TenantScope, groupID string) ([]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	group, err := parseUUID("node group id", groupID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT node_id::text FROM node_group_members WHERE tenant_id=$1 AND group_id=$2
		 ORDER BY position ASC, created_at ASC`, scope.TenantID, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// pgconnCommandTag is the minimal command-tag surface used above without
// importing pgconn just for a helper signature.
type pgconnCommandTag interface {
	RowsAffected() int64
}
