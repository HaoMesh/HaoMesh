// Package tenancy defines the neutral tenant scope shared by engines, storage
// adapters and application services. It intentionally has no storage or
// engine dependencies.
package tenancy

import (
	"fmt"

	"github.com/google/uuid"
)

// Scope is the only way to address tenant-owned data. The ID must come from
// the authenticated request context, never from a request body.
type Scope struct {
	TenantID string
}

func (s Scope) Validate() error {
	if _, err := uuid.Parse(s.TenantID); err != nil {
		return fmt.Errorf("invalid tenant id: %w", err)
	}
	return nil
}
