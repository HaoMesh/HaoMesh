package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// identityPayload contains only fields that affect connectivity. Credentials
// are represented by a fingerprint, never by plaintext, in the final hash.
type identityPayload struct {
	Protocol              string            `json:"protocol"`
	Server                string            `json:"server"`
	Port                  int               `json:"port"`
	CredentialFingerprint string            `json:"credentialFingerprint"`
	Transport             Transport         `json:"transport"`
	Security              Security          `json:"security"`
	Mux                   Mux               `json:"mux"`
	Extra                 map[string]string `json:"extra"`
}

// ComputeIdentity returns a tenant-scoped HMAC identity for a node. Two
// tenants observing the same endpoint get different hashes; the same tenant
// gets a stable hash across source names and query-parameter order.
func ComputeIdentity(tenantID string, n *Node, masterKey []byte) (string, error) {
	if strings.TrimSpace(tenantID) == "" {
		return "", fmt.Errorf("tenant id is required")
	}
	if len(masterKey) == 0 {
		return "", fmt.Errorf("identity key is required")
	}
	n.Normalize()
	if err := n.Validate(); err != nil {
		return "", err
	}
	tenantKey := deriveKey(masterKey, "tenant:"+tenantID)
	payload := identityPayload{
		Protocol:              n.Protocol,
		Server:                n.Server,
		Port:                  n.Port,
		CredentialFingerprint: credentialFingerprint(tenantKey, n),
		Transport:             n.Transport,
		Security:              n.Security,
		Mux:                   n.Mux,
		Extra:                 n.Extra,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal identity payload: %w", err)
	}
	return hmacHex(tenantKey, b), nil
}

// CredentialFingerprint returns the tenant-scoped HMAC of the node's
// credential material. It is the same value ComputeIdentity embeds in the
// identity payload, so ingest can persist it in node_secrets without exposing
// plaintext credentials.
func CredentialFingerprint(tenantID string, n *Node, masterKey []byte) (string, error) {
	if strings.TrimSpace(tenantID) == "" {
		return "", fmt.Errorf("tenant id is required")
	}
	if len(masterKey) == 0 {
		return "", fmt.Errorf("identity key is required")
	}
	n.Normalize()
	tenantKey := deriveKey(masterKey, "tenant:"+tenantID)
	return credentialFingerprint(tenantKey, n), nil
}

func deriveKey(masterKey []byte, label string) []byte {
	h := hmac.New(sha256.New, masterKey)
	_, _ = h.Write([]byte(label))
	return h.Sum(nil)
}

func credentialFingerprint(tenantKey []byte, n *Node) string {
	// The separator prevents ambiguous concatenations such as ("ab","c") vs
	// ("a","bc"). Password is never trimmed.
	material := strings.Join([]string{n.Method, n.UUID, n.Username, n.Password}, "\x00")
	return hmacHex(tenantKey, []byte(material))
}

func hmacHex(key, data []byte) string {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
