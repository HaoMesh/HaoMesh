package model

import "fmt"

// Runtime resource types.
const (
	RuntimeResourcePool  = "pool"
	RuntimeResourceChain = "chain"
	RuntimeResourceShare = "share"
)

// Config engines.
const (
	ConfigEngineMihomo = "mihomo"
)

// Runtime desired actions and statuses.
const (
	RuntimeActionApply    = "apply"
	RuntimeActionRollback = "rollback"
	RuntimeActionStop     = "stop"

	RuntimeStatusStopped = "stopped"
)

// DefaultRuntimeType is the engine runtime every MVP resource uses.
const DefaultRuntimeType = "mihomo"

const (
	// DefaultRuntimeEventLimit is used when a caller asks for zero events.
	DefaultRuntimeEventLimit = 20
	// MaxRuntimeEventLimit caps a runtime-events query.
	MaxRuntimeEventLimit = 100
)

// ErrNoRollbackVersion means no earlier successful config version exists.
var ErrNoRollbackVersion = fmt.Errorf("no rollback config version: %w", ErrNotFound)
