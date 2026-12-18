package model

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNodeGroupNameTaken = errors.New("node group name already exists")
	ErrInvalidNodeGroup   = errors.New("invalid node group")
)

// NodeGroup is an operator-defined organization bucket. Groups never affect
// routing; they are a manual layer on top of tags and saved queries.
type NodeGroup struct {
	ID        string
	Name      string
	Color     string
	SortOrder int
	NodeCount int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type CreateNodeGroupInput struct {
	Name      string
	Color     string
	SortOrder int
}

type UpdateNodeGroupInput struct {
	Name      *string
	Color     *string
	SortOrder *int
}

// ValidateNodeGroupName trims and bounds a group name. Names are unique per
// tenant (case-insensitive, enforced by a database index).
func ValidateNodeGroupName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", errors.New("node group name is required")
	}
	if utf8.RuneCountInString(trimmed) > 64 {
		return "", errors.New("node group name must be at most 64 characters")
	}
	return trimmed, nil
}

// ValidateNodeGroupColor trims and bounds a display color token.
func ValidateNodeGroupColor(color string) string {
	trimmed := strings.TrimSpace(color)
	if utf8.RuneCountInString(trimmed) > 32 {
		return trimmed[:32]
	}
	return trimmed
}
