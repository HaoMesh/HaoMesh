package chain

import (
	"context"
	"fmt"
	"time"

	"nodehub/internal/domain"
	"nodehub/internal/gateway"
	gwruntime "nodehub/internal/gateway/runtime"
	"nodehub/internal/model"
)

// Probe actively starts a short-lived Mihomo process for the chain and asks
// its controller to delay the chain's exit group. The process is stopped before
// returning. This tests the chain topology end-to-end to testURL; it does not
// create a persistent listener or runtime binding.
func (s *Service) Probe(ctx context.Context, ch *model.Chain, cfg gwruntime.Config, testURL string) (int, error) {
	if s == nil || s.nodes == nil {
		return 0, fmt.Errorf("chain: store is not configured")
	}
	if ch == nil {
		return 0, fmt.Errorf("chain: nil chain")
	}
	resolved, err := s.Resolve(ctx, ch)
	if err != nil {
		return 0, err
	}
	nodes := make([]*domain.Node, 0, len(resolved.Hops))
	for _, hop := range resolved.Hops {
		nodes = append(nodes, hop.Node)
	}
	content, err := gateway.RenderChain(gateway.ChainSpec{ChainID: ch.ID, Nodes: nodes})
	if err != nil {
		return 0, fmt.Errorf("chain: render active probe: %w", err)
	}
	group, err := gateway.ChainGroupName(ch.ID)
	if err != nil {
		return 0, err
	}
	proc, err := gwruntime.Start(ctx, cfg, gwruntime.StartOptions{
		PoolID:   "chain-probe-" + ch.ID,
		PoolName: group,
		BaseYAML: content,
	})
	if err != nil {
		return 0, err
	}
	defer func() { _ = proc.Stop(cfg.StopGrace) }()
	timeout := cfg.StartupTimeout
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	return proc.Delay(ctx, group, testURL, timeout)
}
