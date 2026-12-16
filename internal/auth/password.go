// Package auth holds password hashing, session token generation and login
// throttling. It is pure logic: no database, HTTP or config dependency, so the
// API, tests and any future CLI can share it.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// PBKDF2Iterations is the work factor for new password hashes. The scheme
	// name and iteration count are stored with every hash so the cost can be
	// raised later without invalidating existing passwords.
	PBKDF2Iterations = 600_000
	pbkdf2Scheme     = "pbkdf2-sha256"
	saltBytes        = 16
	keyBytes         = 32
)

var (
	// ErrPasswordTooShort and friends are returned by ValidatePassword so the
	// API can map them to a 400 without parsing messages.
	ErrPasswordTooShort = errors.New("password must be at least 10 characters")
	ErrPasswordTooLong  = errors.New("password must be at most 200 characters")
	ErrPasswordIsEmail  = errors.New("password must not be the same as the email address")
	ErrInvalidHash      = errors.New("invalid password hash")
)

// ValidatePassword enforces the minimum policy for a new password. The email is
// compared case-insensitively because it is stored lowercased.
func ValidatePassword(password, email string) error {
	if len(password) < 10 {
		return ErrPasswordTooShort
	}
	if len(password) > 200 {
		return ErrPasswordTooLong
	}
	if email != "" && strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(email)) {
		return ErrPasswordIsEmail
	}
	return nil
}

// HashPassword derives a PBKDF2-HMAC-SHA256 hash with a fresh random salt. The
// returned string is self-describing:
//
//	pbkdf2-sha256$<iterations>$<salt-base64>$<key-base64>
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, PBKDF2Iterations, keyBytes)
	if err != nil {
		return "", fmt.Errorf("derive password key: %w", err)
	}
	return fmt.Sprintf("%s$%d$%s$%s",
		pbkdf2Scheme,
		PBKDF2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword reports whether password matches an encoded hash. A malformed
// hash verifies as false rather than erroring, so callers treat corruption the
// same as a wrong password and never leak which accounts have broken hashes.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != pbkdf2Scheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 || iterations > 10_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is verified against when a login names an unknown email so the
// response time does not reveal whether the account exists.
var dummyHash = func() string {
	h, err := HashPassword("nodehub-dummy-password-not-used")
	if err != nil {
		return ""
	}
	return h
}()

// BurnPasswordCheck performs the same PBKDF2 work as a real verification and
// always fails. Call it on the unknown-email path before returning 401.
func BurnPasswordCheck(password string) {
	if dummyHash != "" {
		_ = VerifyPassword(dummyHash, password)
	}
}
