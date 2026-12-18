package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"haomesh/internal/domain"
	"haomesh/internal/secret"

	"github.com/jackc/pgx/v5"
)

// nodeCredentials mirrors the JSON payload sealed by ingest into node_secrets.
// It never crosses the API boundary in plaintext.
type nodeCredentials struct {
	Method   string `json:"method,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Flow     string `json:"flow,omitempty"`
}

// updateNodeEndpoint applies an identity-relevant edit inside one transaction:
// it rebuilds the canonical domain node, recomputes the tenant-scoped identity
// hash, re-seals the credential envelope under the new fingerprint and only
// then updates the row. Any conflict with another node's identity fails closed.
func (r *NodeRepository) updateNodeEndpoint(ctx context.Context, scope TenantScope, nodeID string, in UpdateNodeInput) (*Node, error) {
	if len(r.store.identityKeyOrNil()) == 0 {
		return nil, errors.New("node edit: tenant identity key is not configured")
	}
	box := r.store.secretBoxOrNil()
	if box == nil {
		return nil, errors.New("node edit: node secret box is not configured")
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var protocol, server string
	var port int
	var transportJSON, securityJSON, muxJSON, extraJSON string
	if err := tx.QueryRow(ctx,
		`SELECT protocol, server, port, transport::text, security::text, mux::text, extra::text
		 FROM nodes WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		scope.TenantID, nodeID).Scan(&protocol, &server, &port, &transportJSON, &securityJSON, &muxJSON, &extraJSON); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("load node for edit: %w", err)
	}

	node := domain.Node{Protocol: protocol, Server: server, Port: port}
	for _, field := range []struct {
		name string
		raw  string
		dst  any
	}{
		{"transport", transportJSON, &node.Transport},
		{"security", securityJSON, &node.Security},
		{"mux", muxJSON, &node.Mux},
		{"extra", extraJSON, &node.Extra},
	} {
		if field.raw == "" {
			continue
		}
		if err := json.Unmarshal([]byte(field.raw), field.dst); err != nil {
			return nil, fmt.Errorf("node edit: decode %s: %w", field.name, err)
		}
	}

	// Existing credentials may be absent for nodes imported before envelopes
	// existed or for test fixtures. Editing endpoint fields is still allowed;
	// credential edits create the envelope.
	var ciphertext, nonce []byte
	var keyVersion int
	var fingerprint string
	err = tx.QueryRow(ctx,
		`SELECT ciphertext, nonce, key_version, credential_fingerprint FROM node_secrets
		 WHERE tenant_id=$1 AND node_id=$2`, scope.TenantID, nodeID).
		Scan(&ciphertext, &nonce, &keyVersion, &fingerprint)
	hasSecret := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("node edit: load credentials: %w", err)
	}
	if hasSecret {
		plaintext, err := box.Open(ciphertext, nonce, secret.CredentialAssociatedData(scope.TenantID, fingerprint), keyVersion)
		if err != nil {
			return nil, fmt.Errorf("node edit: open credentials: %w", err)
		}
		var creds nodeCredentials
		if err := json.Unmarshal(plaintext, &creds); err != nil {
			return nil, fmt.Errorf("node edit: decode credentials: %w", err)
		}
		node.Method, node.UUID, node.Username, node.Password, node.Flow = creds.Method, creds.UUID, creds.Username, creds.Password, creds.Flow
	}

	if in.Protocol != nil {
		node.Protocol = *in.Protocol
	}
	if in.Server != nil {
		node.Server = *in.Server
	}
	if in.Port != nil {
		node.Port = *in.Port
	}
	if in.Transport != nil {
		node.Transport = *in.Transport
	}
	if in.Security != nil {
		node.Security = *in.Security
	}
	if in.Mux != nil {
		node.Mux = *in.Mux
	}
	if in.Extra != nil {
		node.Extra = *in.Extra
	}
	if in.Method != nil {
		node.Method = *in.Method
	}
	if in.UUID != nil {
		node.UUID = *in.UUID
	}
	if in.Username != nil {
		node.Username = *in.Username
	}
	if in.Password != nil {
		node.Password = *in.Password
	}
	if in.Flow != nil {
		node.Flow = *in.Flow
	}
	node.Normalize()
	if err := node.Validate(); err != nil {
		return nil, fmt.Errorf("node edit: invalid node: %w", err)
	}
	var dialerProxy any
	if in.DialerProxyNodeID != nil {
		value := strings.TrimSpace(*in.DialerProxyNodeID)
		if value != "" {
			prependID, err := parseUUID("dialer proxy node id", value)
			if err != nil {
				return nil, fmt.Errorf("node edit: %w", err)
			}
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE tenant_id=$1 AND id=$2)`, scope.TenantID, prependID).Scan(&exists); err != nil {
				return nil, err
			}
			if !exists {
				return nil, fmt.Errorf("node edit: dialer proxy node not found")
			}
			dialerProxy = prependID
		}
	}
	identity, err := domain.ComputeIdentity(scope.TenantID, &node, r.store.identityKeyOrNil())
	if err != nil {
		return nil, fmt.Errorf("node edit: compute identity: %w", err)
	}
	credentialFingerprint, err := domain.CredentialFingerprint(scope.TenantID, &node, r.store.identityKeyOrNil())
	if err != nil {
		return nil, fmt.Errorf("node edit: compute credential fingerprint: %w", err)
	}
	transport, err := json.Marshal(node.Transport)
	if err != nil {
		return nil, err
	}
	security, err := json.Marshal(node.Security)
	if err != nil {
		return nil, err
	}
	mux, err := json.Marshal(node.Mux)
	if err != nil {
		return nil, err
	}
	extra := node.Extra
	if extra == nil {
		extra = map[string]string{}
	}
	extraJSONOut, err := json.Marshal(extra)
	if err != nil {
		return nil, err
	}
	credsJSON, err := json.Marshal(nodeCredentials{
		Method: node.Method, UUID: node.UUID, Username: node.Username, Password: node.Password, Flow: node.Flow,
	})
	if err != nil {
		return nil, err
	}
	ciphertext, nonce, keyVersion, err = box.Seal(credsJSON, secret.CredentialAssociatedData(scope.TenantID, credentialFingerprint))
	if err != nil {
		return nil, fmt.Errorf("node edit: seal credentials: %w", err)
	}

	var alias, note any
	if in.Alias != nil && *in.Alias != "" {
		alias = *in.Alias
	}
	if in.Note != nil && *in.Note != "" {
		note = *in.Note
	}
	if _, err := tx.Exec(ctx,
		`UPDATE nodes SET
		   protocol=$3, server=$4, port=$5, transport=$6::jsonb, security=$7::jsonb, mux=$8::jsonb, extra=$9::jsonb,
		   identity_hash=$10, identity_version=identity_version+1,
		   enabled = CASE WHEN $11::boolean THEN $12::boolean ELSE enabled END,
		   alias = CASE WHEN $13::boolean THEN $14::text ELSE alias END,
		   note = CASE WHEN $15::boolean THEN $16::text ELSE note END,
		   sort_name = CASE WHEN $13::boolean THEN left(COALESCE(NULLIF($14::text,''), NULLIF(alias,''), display_name), 200) ELSE sort_name END,
		   dialer_proxy_node_id = CASE WHEN $17::boolean THEN $18::uuid ELSE dialer_proxy_node_id END,
		   updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, nodeID, node.Protocol, node.Server, node.Port, string(transport), string(security), string(mux), string(extraJSONOut),
		identity, in.Enabled != nil, in.Enabled, in.Alias != nil, alias, in.Note != nil, note, in.DialerProxyNodeID != nil, dialerProxy); err != nil {
		if isUniqueViolation(err) {
			return nil, fmt.Errorf("node edit: another node already has this identity")
		}
		return nil, fmt.Errorf("node edit: update node: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO node_secrets
		 (id, tenant_id, node_id, ciphertext, nonce, key_version, credential_fingerprint)
		 SELECT gen_random_uuid(), $1, $2, $3, $4, $5, $6
		 WHERE NOT EXISTS (SELECT 1 FROM node_secrets WHERE tenant_id=$1 AND node_id=$2)`,
		scope.TenantID, nodeID, ciphertext, nonce, keyVersion, credentialFingerprint); err != nil {
		return nil, fmt.Errorf("node edit: insert credentials: %w", err)
	}
	if hasSecret {
		if _, err := tx.Exec(ctx,
			`UPDATE node_secrets SET ciphertext=$3, nonce=$4, key_version=$5, credential_fingerprint=$6, rotated_at=now()
			 WHERE tenant_id=$1 AND node_id=$2`,
			scope.TenantID, nodeID, ciphertext, nonce, keyVersion, credentialFingerprint); err != nil {
			return nil, fmt.Errorf("node edit: update credentials: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.getByID(ctx, scope, nodeID, true)
}
