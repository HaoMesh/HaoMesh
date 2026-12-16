// Package storeadapter resolves node credentials from store and the envelope
// secret box. Delivery services depend only on the credential.Resolver port;
// only composition roots import this package.
package storeadapter

import (
	"context"
	"encoding/json"
	"fmt"

	"nodehub/internal/credential"
	"nodehub/internal/secret"
	"nodehub/internal/store"
	"nodehub/internal/tenancy"
)

// secretBatch mirrors NodeSecretRepository's lookup bound while allowing the
// full share/pool node range.
const secretBatch = 5000

type Resolver struct {
	repo *store.NodeSecretRepository
	box  *secret.Box
}

func New(st *store.Store, box *secret.Box) *Resolver {
	return &Resolver{repo: store.NewNodeSecretRepository(st), box: box}
}

func (r *Resolver) Resolve(ctx context.Context, scope tenancy.Scope, nodeIDs []string) (credential.Resolution, error) {
	out := credential.Resolution{
		Credentials: make(map[string]credential.Set, len(nodeIDs)),
		Errors:      make(map[string]error),
	}
	if len(nodeIDs) == 0 {
		return out, nil
	}
	if r.box == nil {
		return out, nil
	}
	secrets := make([]store.NodeSecret, 0, len(nodeIDs))
	for start := 0; start < len(nodeIDs); start += secretBatch {
		end := min(start+secretBatch, len(nodeIDs))
		batch, err := r.repo.GetByNodeIDs(ctx, scope, nodeIDs[start:end])
		if err != nil {
			return out, fmt.Errorf("load node secrets: %w", err)
		}
		secrets = append(secrets, batch...)
	}
	for _, sec := range secrets {
		plaintext, err := r.box.Open(sec.Ciphertext, sec.Nonce,
			secret.CredentialAssociatedData(scope.TenantID, sec.CredentialFingerprint), sec.KeyVersion)
		if err != nil {
			out.Errors[sec.NodeID] = fmt.Errorf("decrypt node credentials: %w", err)
			continue
		}
		var set credential.Set
		if err := json.Unmarshal(plaintext, &set); err != nil {
			out.Errors[sec.NodeID] = fmt.Errorf("decode node credentials: %w", err)
			continue
		}
		out.Credentials[sec.NodeID] = set
	}
	return out, nil
}

var _ credential.Resolver = (*Resolver)(nil)
