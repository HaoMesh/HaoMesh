// Package storeadapter wires the detection engine's ports to store and the
// node secret box. The engine core stays free of storage dependencies; only
// the composition roots import this package.
package storeadapter

import (
	"context"
	"fmt"

	"nodehub/internal/credential"
	credentialstore "nodehub/internal/credential/storeadapter"
	"nodehub/internal/domain"
	"nodehub/internal/engine/detection"
	"nodehub/internal/secret"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

// NodeSource loads the full canonical node and decrypted credentials.
type NodeSource struct {
	probes      *store.ProbeRepository
	credentials credential.Resolver
}

func NewNodeSource(st *store.Store, box *secret.Box) *NodeSource {
	return &NodeSource{
		probes:      store.NewProbeRepository(st),
		credentials: credentialstore.New(st, box),
	}
}

func (s *NodeSource) Node(ctx context.Context, scope tenancy.Scope, nodeID string) (*domain.Node, *detection.NodeCredentials, error) {
	// nodeID is an identifier, not a query expression: Search would interpret a
	// UUID as a display-name/server term and fail to find the node.
	rows, err := s.probes.ProbeNodes(ctx, scope, []string{nodeID})
	if err != nil {
		return nil, nil, fmt.Errorf("detection node lookup: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("detection node lookup: %w", store.ErrNotFound)
	}
	node, err := rows[0].DomainNode()
	if err != nil {
		return nil, nil, fmt.Errorf("detection node lookup: %w", err)
	}
	resolution, err := s.credentials.Resolve(ctx, scope, []string{rows[0].ID})
	if err != nil {
		return nil, nil, fmt.Errorf("detection node credentials: %w", err)
	}
	if nodeErr := resolution.Errors[rows[0].ID]; nodeErr != nil {
		return nil, nil, fmt.Errorf("detection node credentials: %w", nodeErr)
	}
	set, ok := resolution.Credentials[rows[0].ID]
	if !ok {
		return node, nil, nil
	}
	return node, &detection.NodeCredentials{
		Method: set.Method, UUID: set.UUID, Username: set.Username,
		Password: set.Password, Flow: set.Flow,
	}, nil
}

var _ detection.NodeSource = (*NodeSource)(nil)

// PlanRepository adapts scope resolution and result persistence.
type PlanRepository struct {
	repo *store.DetectionPlanRepository
}

func NewPlanRepository(st *store.Store) *PlanRepository {
	return &PlanRepository{repo: store.NewDetectionPlanRepository(st)}
}

func (r *PlanRepository) ResolveNodes(ctx context.Context, scope tenancy.Scope, expression string) ([]string, error) {
	return r.repo.ResolveNodes(ctx, scope, expression)
}

func (r *PlanRepository) SaveResult(ctx context.Context, scope tenancy.Scope, result detection.ResultRecord) error {
	return r.repo.CreateResult(ctx, scope, store.DetectionResult{
		PlanID:     result.PlanID,
		NodeID:     result.NodeID,
		Target:     result.Target,
		Status:     result.Status,
		Evidence:   result.Evidence,
		HTTPStatus: result.HTTPStatus,
		DurationMS: result.DurationMS,
		ProbedAt:   result.ProbedAt,
	})
}

var _ detection.NodeResolver = (*PlanRepository)(nil)
var _ detection.ResultSink = (*PlanRepository)(nil)

// Plan converts a stored plan into the engine-local execution input.
func Plan(plan *store.DetectionPlan) detection.Plan {
	if plan == nil {
		return detection.Plan{}
	}
	targets := make([]detection.Target, 0, len(plan.Targets))
	for _, target := range plan.Targets {
		targets = append(targets, detection.Target{
			Name:         target.Name,
			URL:          target.URL,
			ExpectMarker: target.ExpectMarker,
		})
	}
	return detection.Plan{
		ID:              plan.ID,
		ScopeExpression: plan.ScopeExpression,
		Targets:         targets,
	}
}
