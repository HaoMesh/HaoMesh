package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpSecretSize = 20
	totpPeriod     = 30
	totpDigits     = 6
)

// GenerateTOTPSecret generates a 160-bit Base32-encoded TOTP secret without padding.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, totpSecretSize)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

func normalizeTOTPSecret(secret string) string {
	secret = strings.ToUpper(strings.TrimSpace(secret))
	secret = strings.ReplaceAll(secret, " ", "")
	secret = strings.ReplaceAll(secret, "-", "")
	return secret
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	secret = normalizeTOTPSecret(secret)
	if secret == "" {
		return nil, fmt.Errorf("empty totp secret")
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		key, err = base32.StdEncoding.DecodeString(secret)
		if err != nil {
			return nil, err
		}
	}
	return key, nil
}

func generateTOTP(secret string, counter uint64) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	if _, err := mac.Write(buf[:]); err != nil {
		return "", err
	}
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < totpDigits; i++ {
		mod *= 10
	}
	code %= mod
	return fmt.Sprintf("%0*d", totpDigits, code), nil
}

// VerifyTOTP checks whether a 6-digit code matches the current +/-1 30s window.
func VerifyTOTP(secret, code string) bool {
	_, ok := VerifyTOTPStep(secret, code, time.Now())
	return ok
}

// VerifyTOTPStep returns the TOTP time-step that matched the 6-digit code in
// the current +/-1 30s window. Callers that store the last consumed step use it
// to reject replays of an already accepted code.
func VerifyTOTPStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0, false
	}
	counter := uint64(now.Unix() / totpPeriod)
	for _, delta := range []int64{-1, 0, 1} {
		c := int64(counter) + delta
		if c < 0 {
			continue
		}
		expected, err := generateTOTP(secret, uint64(c))
		if err != nil {
			continue
		}
		if hmac.Equal([]byte(expected), []byte(code)) {
			return c, true
		}
	}
	return 0, false
}

// FormatOTPAuthURI formats a standard otpauth:// URI for authenticator apps.
func FormatOTPAuthURI(issuer, account, secret string) string {
	if strings.TrimSpace(issuer) == "" {
		issuer = "HaoMesh"
	}
	label := issuer + ":" + account
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprintf("%d", totpDigits))
	q.Set("period", fmt.Sprintf("%d", totpPeriod))
	return "otpauth://totp/" + url.PathEscape(label) + "?" + q.Encode()
}
