package model

import (
	"time"
)

// SavedQuery is one named node query expression.
type SavedQuery struct {
	ID         string
	TenantID   string
	Name       string
	Expression string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
