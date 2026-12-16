package model

import "errors"

// ErrNotFound is the shared not-found sentinel for tenant-scoped reads.
var ErrNotFound = errors.New("not found")

// ErrNameConflict marks a duplicate tenant-scoped name.
var ErrNameConflict = errors.New("name conflict")
