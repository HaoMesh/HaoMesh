// Package secret provides envelope encryption for stored node credentials.
//
// A Box derives AES-256-GCM keys from configured key material. Each envelope
// is bound to a tenant and node through associated data, so ciphertext cannot
// be moved between nodes or tenants even if an attacker can write the table.
//
// Production deployments should configure a dedicated node-secret key
// (NODE_SECRET_KEY) sourced from a secret manager or KMS. The tenant identity
// key is only a development fallback.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync"
)

var (
	// ErrDecrypt is returned for any authentication failure. It deliberately
	// does not distinguish tampering, a wrong key, or a wrong associated data
	// value, so callers cannot use it as an oracle.
	ErrDecrypt = errors.New("secret: decrypt failed")
	// ErrUnknownKeyVersion means the key version is not configured in this Box.
	ErrUnknownKeyVersion = errors.New("secret: unknown key version")
)

// derivationLabel is part of the on-disk encryption domain: it feeds HKDF key
// derivation, so every stored envelope is bound to it. Renaming it requires
// re-sealing existing ciphertext (see the rekey step in migrations/README.md).
const derivationLabel = "haomesh/node-secret"

// Box encrypts and decrypts credential envelopes. It is safe for concurrent
// use.
type Box struct {
	mu             sync.RWMutex
	primaryVersion int
	keys           map[int][]byte
}

// New builds a Box with key version 1.
func New(keyMaterial []byte) (*Box, error) {
	return NewWithKeyVersion(keyMaterial, 1)
}

// NewLabeled builds a Box with an explicit derivation label. It exists only for
// the one-shot rekey migration that must open envelopes sealed under the
// pre-rename label; production code always uses New.
func NewLabeled(keyMaterial []byte, label string, version int) (*Box, error) {
	if len(keyMaterial) == 0 {
		return nil, fmt.Errorf("secret: key material is required")
	}
	if version <= 0 {
		return nil, fmt.Errorf("secret: key version must be positive")
	}
	return &Box{
		primaryVersion: version,
		keys:           map[int][]byte{version: deriveKeyLabeled(keyMaterial, label, version)},
	}, nil
}

func deriveKeyLabeled(material []byte, label string, version int) []byte {
	h := hmac.New(sha256.New, material)
	_, _ = fmt.Fprintf(h, "%s/v%d", label, version)
	return h.Sum(nil)
}

// NewWithKeyVersion builds a Box whose Seal output uses version. Use
// AddKeyVersion to keep older versions available for decryption during
// rotation.
func NewWithKeyVersion(keyMaterial []byte, version int) (*Box, error) {
	if len(keyMaterial) == 0 {
		return nil, fmt.Errorf("secret: key material is required")
	}
	if version <= 0 {
		return nil, fmt.Errorf("secret: key version must be positive")
	}
	return &Box{
		primaryVersion: version,
		keys:           map[int][]byte{version: deriveKey(keyMaterial, version)},
	}, nil
}

// AddKeyVersion makes an older (or new) key version available for Open. It
// does not change the version used by Seal.
func (b *Box) AddKeyVersion(version int, keyMaterial []byte) error {
	if b == nil {
		return fmt.Errorf("secret: box is nil")
	}
	if len(keyMaterial) == 0 {
		return fmt.Errorf("secret: key material is required")
	}
	if version <= 0 {
		return fmt.Errorf("secret: key version must be positive")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.keys[version]; ok {
		return fmt.Errorf("secret: key version %d is already configured", version)
	}
	b.keys[version] = deriveKey(keyMaterial, version)
	return nil
}

// Version returns the key version that Seal will use.
func (b *Box) Version() int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.primaryVersion
}

// Seal encrypts plaintext with the primary key. The returned nonce must be
// stored next to the ciphertext together with the key version. associatedData
// must be supplied unchanged to Open; use NodeAssociatedData to bind an
// envelope to its tenant and node.
func (b *Box) Seal(plaintext, associatedData []byte) (ciphertext, nonce []byte, keyVersion int, err error) {
	if b == nil {
		return nil, nil, 0, fmt.Errorf("secret: box is nil")
	}
	b.mu.RLock()
	version := b.primaryVersion
	key, ok := b.keys[version]
	b.mu.RUnlock()
	if !ok {
		return nil, nil, 0, ErrUnknownKeyVersion
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, 0, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, 0, fmt.Errorf("secret: read nonce: %w", err)
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, bindVersion(version, associatedData))
	return ciphertext, nonce, version, nil
}

// Open decrypts a previously sealed envelope. It rejects tampered ciphertext
// or nonce, a wrong key, an unknown key version, and mismatched associated
// data.
func (b *Box) Open(ciphertext, nonce, associatedData []byte, keyVersion int) ([]byte, error) {
	if b == nil {
		return nil, fmt.Errorf("secret: box is nil")
	}
	b.mu.RLock()
	key, ok := b.keys[keyVersion]
	b.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %d", ErrUnknownKeyVersion, keyVersion)
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, ErrDecrypt
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, bindVersion(keyVersion, associatedData))
	if err != nil {
		return nil, ErrDecrypt
	}
	return plaintext, nil
}

// NodeAssociatedData returns the associated data that binds a credential
// envelope to one tenant and node. Callers must pass the same bytes to Open.
func NodeAssociatedData(tenantID, nodeID string) []byte {
	return []byte("tenant=" + tenantID + "\x00node=" + nodeID)
}

// CredentialAssociatedData binds an envelope to a tenant and the stable
// credential fingerprint. Ingest uses this form because the node id returned by
// an idempotent upsert is not known until after encryption; the fingerprint is
// stable across re-imports and still prevents cross-tenant or cross-credential
// ciphertext swaps.
func CredentialAssociatedData(tenantID, fingerprint string) []byte {
	return []byte("tenant=" + tenantID + "\x00credential=" + fingerprint)
}

// ConfigVersionAssociatedData binds a rendered engine config envelope to one
// tenant and one config version. The version id is generated before sealing, so
// ciphertext cannot be moved to another tenant or version even by someone who
// can write config_versions. It deliberately contains no credential values.
func ConfigVersionAssociatedData(tenantID, versionID string) []byte {
	return []byte("haomesh/config-version/v1\x00tenant=" + tenantID + "\x00version=" + versionID)
}

// PoolPasswordAssociatedData binds a sealed pool inbound password envelope to
// one tenant and one pool. The pool id is generated before sealing, so a
// ciphertext cannot be moved to another pool or tenant even by someone who can
// write the pools table.
func PoolPasswordAssociatedData(tenantID, poolID string) []byte {
	return []byte("haomesh/pool-password/v1\x00tenant=" + tenantID + "\x00pool=" + poolID)
}

// SnapshotAssociatedData binds a sealed source_snapshots envelope to one
// tenant and snapshot id. Raw subscription payloads contain node credentials,
// so at-rest storage is encrypted instead of plaintext text.
func SnapshotAssociatedData(tenantID, snapshotID string) []byte {
	return []byte("haomesh/snapshot/v1\x00tenant=" + tenantID + "\x00snapshot=" + snapshotID)
}

// APITokenAssociatedData binds a recoverable API token envelope to one tenant
// and token id so ciphertext cannot be swapped across tenants or rows.
func APITokenAssociatedData(tenantID, tokenID string) []byte {
	return []byte("haomesh/api-token/v1\x00tenant=" + tenantID + "\x00token=" + tokenID)
}

// deriveKey turns arbitrarily shaped configured material into a 32-byte key
// with HMAC-SHA256. The label plus version makes keys for different purposes
// and versions independent even when the configured material is reused.
func deriveKey(material []byte, version int) []byte {
	h := hmac.New(sha256.New, material)
	_, _ = fmt.Fprintf(h, "%s/v%d", derivationLabel, version)
	return h.Sum(nil)
}

func bindVersion(version int, associatedData []byte) []byte {
	prefix := []byte(fmt.Sprintf("v%d\x00", version))
	out := make([]byte, 0, len(prefix)+len(associatedData))
	out = append(out, prefix...)
	out = append(out, associatedData...)
	return out
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secret: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret: new gcm: %w", err)
	}
	return gcm, nil
}
