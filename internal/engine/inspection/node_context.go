package inspection

import (
	"context"
	"strings"
)

// NodeContext carries the node attributes that decide which connectivity
// targets are meaningful for it. The zero value keeps the worldwide default
// target list.
type NodeContext struct {
	SourceCategory string
	Country        string
	DisplayName    string
}

// CNConnectivity reports whether the node faces mainland China: the
// transparent pool is filled from Chinese free-proxy lists (mostly HTTP
// proxies that can only reach domestic endpoints), an observed country CN is
// direct evidence, and a "-CN-" marker in the display name is the last hint.
// Such a node must not be judged dead because it cannot reach overseas 204
// endpoints.
func (c NodeContext) CNConnectivity() bool {
	if strings.EqualFold(strings.TrimSpace(c.SourceCategory), "transparent") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(c.Country), "CN") {
		return true
	}
	return strings.Contains(strings.ToUpper(c.DisplayName), "-CN-")
}

type nodeContextKey struct{}

// withNodeContext attaches the node context to the context that reaches the
// individual checks.
func withNodeContext(ctx context.Context, nc NodeContext) context.Context {
	return context.WithValue(ctx, nodeContextKey{}, nc)
}

func nodeContextFrom(ctx context.Context) NodeContext {
	if ctx == nil {
		return NodeContext{}
	}
	nc, _ := ctx.Value(nodeContextKey{}).(NodeContext)
	return nc
}
