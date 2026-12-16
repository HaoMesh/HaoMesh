package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// maxNodeSecretIDs bounds GetByNodeIDs so one call cannot build an unbounded
// ANY(array) parameter.
const maxNodeSecretIDs = 5000

// NodeSecret is the persisted envelope for a node's rendering credentials.
// Ciphertext and nonce are opaque to the store; callers use internal/secret to
// seal and open them. Plaintext credentials never reach this layer's SQL.
type NodeSecret struct {
	ID                    string
	TenantID              string
	NodeID                string
	Ciphertext            []byte
	Nonce                 []byte
	KeyVersion            int
	CredentialFingerprint string
	CreatedAt             time.Time
	RotatedAt             *time.Time
}

// NodeSecretRepository reads and writes encrypted credentials. Every method is
// tenant-scoped; a node id from another tenant resolves to ErrNotFound rather
// than exposing its envelope.
type NodeSecretRepository struct {
	store *Store
}

func NewNodeSecretRepository(s *Store) *NodeSecretRepository {
	return &NodeSecretRepository{store: s}
}

// Upsert inserts or replaces a node's envelope. rotated_at advances only when
// the credential fingerprint or key version changes, so re-importing the same
// credentials does not look like a rotation even though the random nonce makes
// the ciphertext bytes differ.
func (r *NodeSecretRepository) Upsert(ctx context.Context, scope TenantScope, in NodeSecret) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if in.TenantID != "" && in.TenantID != scope.TenantID {
		return fmt.Errorf("node secret: tenant mismatch")
	}
	nodeID, err := parseUUID("node id", in.NodeID)
	if err != nil {
		return err
	}
	if len(in.Ciphertext) == 0 {
		return fmt.Errorf("node secret: ciphertext is required")
	}
	if len(in.Nonce) == 0 {
		return fmt.Errorf("node secret: nonce is required")
	}
	if in.KeyVersion <= 0 {
		return fmt.Errorf("node secret: key version must be positive")
	}
	if strings.TrimSpace(in.CredentialFingerprint) == "" {
		return fmt.Errorf("node secret: credential fingerprint is required")
	}
	id := in.ID
	if id == "" {
		id = uuid.NewString()
	} else if _, err := parseUUID("node secret id", id); err != nil {
		return err
	}

	_, err = r.store.pool.Exec(ctx,
		`INSERT INTO node_secrets
		 (id, tenant_id, node_id, ciphertext, nonce, key_version, credential_fingerprint)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)
		 ON CONFLICT (tenant_id, node_id) DO UPDATE SET
		   ciphertext = EXCLUDED.ciphertext,
		   nonce = EXCLUDED.nonce,
		   key_version = EXCLUDED.key_version,
		   credential_fingerprint = EXCLUDED.credential_fingerprint,
		   rotated_at = CASE
		     WHEN node_secrets.credential_fingerprint IS DISTINCT FROM EXCLUDED.credential_fingerprint
		       OR node_secrets.key_version IS DISTINCT FROM EXCLUDED.key_version
		     THEN now()
		     ELSE node_secrets.rotated_at
		   END`,
		id, scope.TenantID, nodeID, in.Ciphertext, in.Nonce, in.KeyVersion, in.CredentialFingerprint)
	if err != nil {
		return fmt.Errorf("upsert node secret: %w", err)
	}
	return nil
}

// Get returns one tenant-scoped envelope. ErrNotFound covers both a missing
// row and a row owned by another tenant.
func (r *NodeSecretRepository) Get(ctx context.Context, scope TenantScope, nodeID string) (*NodeSecret, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	nodeID, err := parseUUID("node id", nodeID)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT id::text, tenant_id::text, node_id::text, ciphertext, nonce,
		        key_version, credential_fingerprint, created_at, rotated_at
		 FROM node_secrets
		 WHERE tenant_id = $1 AND node_id = $2`,
		scope.TenantID, nodeID)
	secret, err := scanNodeSecret(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get node secret: %w", err)
	}
	return secret, nil
}

// GetByNodeIDs returns envelopes for the requested ids in deterministic node
// order. Unknown ids and ids owned by another tenant are omitted, never
// leaked. The input is bounded by maxNodeSecretIDs.
func (r *NodeSecretRepository) GetByNodeIDs(ctx context.Context, scope TenantScope, nodeIDs []string) ([]NodeSecret, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(nodeIDs) == 0 {
		return []NodeSecret{}, nil
	}
	if len(nodeIDs) > maxNodeSecretIDs {
		return nil, fmt.Errorf("node secrets: %d node ids exceed limit %d", len(nodeIDs), maxNodeSecretIDs)
	}
	validated := make([]string, 0, len(nodeIDs))
	seen := make(map[string]struct{}, len(nodeIDs))
	for _, id := range nodeIDs {
		parsed, err := parseUUID("node id", id)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[parsed]; ok {
			continue
		}
		seen[parsed] = struct{}{}
		validated = append(validated, parsed)
	}

	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, node_id::text, ciphertext, nonce,
		        key_version, credential_fingerprint, created_at, rotated_at
		 FROM node_secrets
		 WHERE tenant_id = $1 AND node_id = ANY($2::uuid[])
		 ORDER BY node_id`,
		scope.TenantID, validated)
	if err != nil {
		return nil, fmt.Errorf("get node secrets: %w", err)
	}
	defer rows.Close()

	out := make([]NodeSecret, 0, len(validated))
	for rows.Next() {
		s, err := scanNodeSecret(rows)
		if err != nil {
			return nil, fmt.Errorf("get node secrets: %w", err)
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

type nodeSecretScanner interface {
	Scan(dest ...any) error
}

func scanNodeSecret(row nodeSecretScanner) (*NodeSecret, error) {
	var s NodeSecret
	var rotatedAt pgtype.Timestamptz
	if err := row.Scan(&s.ID, &s.TenantID, &s.NodeID, &s.Ciphertext, &s.Nonce,
		&s.KeyVersion, &s.CredentialFingerprint, &s.CreatedAt, &rotatedAt); err != nil {
		return nil, err
	}
	if rotatedAt.Valid {
		t := rotatedAt.Time
		s.RotatedAt = &t
	}
	return &s, nil
}
