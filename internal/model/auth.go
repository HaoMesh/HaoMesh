package model

import (
	"errors"
	"time"
)

// ErrSetupComplete is returned when first-run setup is attempted after any user
// already exists. The window is permanent: once an account exists, the public
// setup endpoint stays closed.
var ErrSetupComplete = errors.New("setup already completed")

// ErrInvalidCredentials is returned by login when the email is unknown or the
// password does not match. Callers must not distinguish the two cases.
var ErrInvalidCredentials = errors.New("invalid credentials")

// User is the neutral account DTO. PasswordHash is never serialized to clients.
type User struct {
	ID           string
	Email        string
	DisplayName  string
	Status       string
	PasswordHash string
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Session is an opaque login session. Only the token hash is stored.
type Session struct {
	ID         string
	UserID     string
	TenantID   string
	TokenHash  string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

// Principal is the authenticated caller attached to a request: the user, the
// tenant the session/token was issued for, and either a session ID or an API token.
type Principal struct {
	User       User
	Tenant     Tenant
	SessionID  string
	Role       string
	AuthMethod string
	APITokenID string
	Scopes     []string
}

// APIToken represents a scoped credential used by external agents or automation
// scripts via `Authorization: Bearer <token>`.
type APIToken struct {
	ID          string
	TenantID    string
	UserID      string
	Name        string
	TokenPrefix string
	TokenHash   string
	Scopes      []string
	ExpiresAt   *time.Time
	LastUsedAt  *time.Time
	CreatedAt   time.Time
	RevokedAt   *time.Time
	// Recoverable is true when the sealed plaintext is stored and can be
	// revealed by an owner/admin session.
	Recoverable bool
	// Plaintext is an input-only field for Create (never serialized back).
	Plaintext string
}
