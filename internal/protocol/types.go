package protocol

import "haomesh/internal/domain"

// Aliases keep the codec implementation readable while the canonical types
// remain owned by the domain package.
type Node = domain.Node
type Transport = domain.Transport
type Security = domain.Security
