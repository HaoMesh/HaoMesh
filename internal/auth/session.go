package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"
)

const (
	// TokenBytes is the entropy of a session token before base64url encoding.
	TokenBytes = 32
	// DefaultSessionTTL is used when AUTH_SESSION_TTL_HOURS is not configured.
	DefaultSessionTTL = 7 * 24 * time.Hour
)

// NewSessionToken returns an opaque bearer token for the session cookie and the
// SHA-256 hex hash stored in the database. Only the hash is ever persisted.
func NewSessionToken() (token, hash string, err error) {
	raw := make([]byte, TokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generate session token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, HashSessionToken(token), nil
}

// HashSessionToken returns the lowercase hex SHA-256 of a session token. The
// lookup column stores this value, so a database leak does not expose live
// cookies.
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
