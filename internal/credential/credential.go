// Package credential defines the neutral node-credential port used by
// delivery services. Storage and envelope encryption belong to the adapter.
package credential

import (
	"context"

	"nodehub/internal/tenancy"
)

// Set is the decrypted credential material required to render a node.
type Set struct {
	Method   string `json:"method,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Flow     string `json:"flow,omitempty"`
}

// Resolution carries decrypted credentials and per-node failures. A missing
// credential without an error means the node has no stored secret.
type Resolution struct {
	Credentials map[string]Set
	Errors      map[string]error
}

// Resolver loads credential material for one tenant scope.
type Resolver interface {
	Resolve(ctx context.Context, scope tenancy.Scope, nodeIDs []string) (Resolution, error)
}
