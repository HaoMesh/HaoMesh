package rekey

import (
	"context"
	"encoding/base64"
	"strings"

	"fmt"

	"haomesh/internal/secret"
	"haomesh/internal/store"
)

// legacyBox derives keys from the pre-rename label. It is a local copy of the
// old derivation so production code carries no alias.
func legacyBox(material []byte) (*secret.Box, error) {
	return secret.NewLabeled(material, legacyDerivationLabel, 1)
}

// currentBox derives keys with the current label.
func currentBox(material []byte) (*secret.Box, error) {
	return secret.New(material)
}

// aad builds an associated-data value for one domain label.
func aad(label, rest string) []byte {
	return []byte(label + rest)
}

func rekeyNodeSecrets(ctx context.Context, st *store.Store, oldBox, newBox *secret.Box, res *Result) error {
	rows, err := st.Pool().Query(ctx,
		`SELECT tenant_id::text, node_id::text, ciphertext, nonce, key_version, credential_fingerprint
		 FROM node_secrets`)
	if err != nil {
		return fmt.Errorf("rekey: list node secrets: %w", err)
	}
	type row struct {
		tenantID    string
		nodeID      string
		ciphertext  []byte
		nonce       []byte
		keyVersion  int
		fingerprint string
	}
	var batch []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.tenantID, &r.nodeID, &r.ciphertext, &r.nonce, &r.keyVersion, &r.fingerprint); err != nil {
			rows.Close()
			return fmt.Errorf("rekey: scan node secret: %w", err)
		}
		batch = append(batch, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("rekey: iterate node secrets: %w", err)
	}

	repo := store.NewNodeSecretRepository(st)
	for _, r := range batch {
		// The node credential AAD carries no domain label, so the same bytes
		// open under either box; only the derived key changed.
		credentialAAD := []byte("tenant=" + r.tenantID + "\x00credential=" + r.fingerprint)
		plain, err := oldBox.Open(r.ciphertext, r.nonce, credentialAAD, r.keyVersion)
		if err != nil {
			// Already rekeyed (or genuinely undecryptable): verify against the
			// new box before reporting it as broken.
			if _, newErr := newBox.Open(r.ciphertext, r.nonce, credentialAAD, r.keyVersion); newErr == nil {
				res.AlreadyCurrent++
				continue
			}
			res.Undecryptable++
			res.UndecryptableIDs = append(res.UndecryptableIDs, "node_secret:"+r.nodeID)
			continue
		}
		ct, nonce, version, err := newBox.Seal(plain, credentialAAD)
		if err != nil {
			return fmt.Errorf("rekey: seal node secret %s: %w", r.nodeID, err)
		}
		scope := store.TenantScope{TenantID: r.tenantID}
		if err := repo.Upsert(ctx, scope, store.NodeSecret{
			TenantID:              r.tenantID,
			NodeID:                r.nodeID,
			Ciphertext:            ct,
			Nonce:                 nonce,
			KeyVersion:            version,
			CredentialFingerprint: r.fingerprint,
		}); err != nil {
			return fmt.Errorf("rekey: write node secret %s: %w", r.nodeID, err)
		}
		res.NodeSecrets++
	}
	return nil
}

func rekeyConfigVersions(ctx context.Context, st *store.Store, oldBox, newBox *secret.Box, res *Result) error {
	rows, err := st.Pool().Query(ctx,
		`SELECT tenant_id::text, id::text, content_ciphertext, content_nonce, key_version
		 FROM config_versions`)
	if err != nil {
		return fmt.Errorf("rekey: list config versions: %w", err)
	}
	defer rows.Close()
	type upd struct {
		tenantID, id string
		ct, nonce    []byte
		version      int
	}
	var updates []upd
	for rows.Next() {
		var tenantID, id string
		var ct, nonce []byte
		var version int
		if err := rows.Scan(&tenantID, &id, &ct, &nonce, &version); err != nil {
			return fmt.Errorf("rekey: scan config version: %w", err)
		}
		if len(ct) == 0 {
			res.Skipped++
			continue
		}
		oldAAD := aad(legacyConfigVersionLabel, "\x00tenant="+tenantID+"\x00version="+id)
		newAAD := aad("haomesh/config-version/v1", "\x00tenant="+tenantID+"\x00version="+id)
		plain, err := oldBox.Open(ct, nonce, oldAAD, version)
		if err != nil {
			if _, newErr := newBox.Open(ct, nonce, newAAD, version); newErr == nil {
				res.AlreadyCurrent++
				continue
			}
			res.Undecryptable++
			res.UndecryptableIDs = append(res.UndecryptableIDs, "config_version:"+id)
			continue
		}
		nct, nnonce, nversion, err := newBox.Seal(plain, newAAD)
		if err != nil {
			return fmt.Errorf("rekey: seal config version %s: %w", id, err)
		}
		updates = append(updates, upd{tenantID, id, nct, nnonce, nversion})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("rekey: iterate config versions: %w", err)
	}
	for _, u := range updates {
		if _, err := st.Pool().Exec(ctx,
			`UPDATE config_versions SET content_ciphertext=$1, content_nonce=$2, key_version=$3
			 WHERE tenant_id=$4 AND id=$5`, u.ct, u.nonce, u.version, u.tenantID, u.id); err != nil {
			return fmt.Errorf("rekey: update config version %s: %w", u.id, err)
		}
		res.ConfigVersions++
	}
	return nil
}

func rekeyPoolPasswords(ctx context.Context, st *store.Store, oldBox, newBox *secret.Box, res *Result) error {
	rows, err := st.Pool().Query(ctx,
		`SELECT tenant_id::text, id::text, password_ciphertext, password_nonce, password_key_version
		 FROM pools WHERE password_ciphertext IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("rekey: list pool passwords: %w", err)
	}
	defer rows.Close()
	type upd struct {
		tenantID, id string
		ct, nonce    []byte
		version      int
	}
	var updates []upd
	for rows.Next() {
		var tenantID, id string
		var ct, nonce []byte
		var version int
		if err := rows.Scan(&tenantID, &id, &ct, &nonce, &version); err != nil {
			return fmt.Errorf("rekey: scan pool password: %w", err)
		}
		if len(ct) == 0 {
			res.Skipped++
			continue
		}
		oldAAD := aad(legacyPoolPasswordLabel, "\x00tenant="+tenantID+"\x00pool="+id)
		newAAD := aad("haomesh/pool-password/v1", "\x00tenant="+tenantID+"\x00pool="+id)
		plain, err := oldBox.Open(ct, nonce, oldAAD, version)
		if err != nil {
			if _, newErr := newBox.Open(ct, nonce, newAAD, version); newErr == nil {
				res.AlreadyCurrent++
				continue
			}
			res.Undecryptable++
			res.UndecryptableIDs = append(res.UndecryptableIDs, "pool_password:"+id)
			continue
		}
		nct, nnonce, nversion, err := newBox.Seal(plain, newAAD)
		if err != nil {
			return fmt.Errorf("rekey: seal pool password %s: %w", id, err)
		}
		updates = append(updates, upd{tenantID, id, nct, nnonce, nversion})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("rekey: iterate pool passwords: %w", err)
	}
	for _, u := range updates {
		if _, err := st.Pool().Exec(ctx,
			`UPDATE pools SET password_ciphertext=$1, password_nonce=$2, password_key_version=$3
			 WHERE tenant_id=$4 AND id=$5`, u.ct, u.nonce, u.version, u.tenantID, u.id); err != nil {
			return fmt.Errorf("rekey: update pool password %s: %w", u.id, err)
		}
		res.PoolPasswords++
	}
	return nil
}

func rekeySnapshots(ctx context.Context, st *store.Store, oldBox, newBox *secret.Box, res *Result) error {
	rows, err := st.Pool().Query(ctx,
		`SELECT tenant_id::text, id::text, content_ref FROM source_snapshots
		 WHERE content_ref LIKE 'sealed:v1:%'`)
	if err != nil {
		return fmt.Errorf("rekey: list snapshots: %w", err)
	}
	defer rows.Close()
	type upd struct {
		tenantID, id, ref string
	}
	var updates []upd
	for rows.Next() {
		var tenantID, id, ref string
		if err := rows.Scan(&tenantID, &id, &ref); err != nil {
			return fmt.Errorf("rekey: scan snapshot: %w", err)
		}
		ct, nonce, version, err := decodeSealedRef(ref)
		if err != nil {
			res.Skipped++
			continue
		}
		oldAAD := aad(legacySnapshotLabel, "\x00tenant="+tenantID+"\x00snapshot="+id)
		newAAD := aad("haomesh/snapshot/v1", "\x00tenant="+tenantID+"\x00snapshot="+id)
		plain, err := oldBox.Open(ct, nonce, oldAAD, version)
		if err != nil {
			if _, newErr := newBox.Open(ct, nonce, newAAD, version); newErr == nil {
				res.AlreadyCurrent++
				continue
			}
			res.Undecryptable++
			res.UndecryptableIDs = append(res.UndecryptableIDs, "snapshot:"+id)
			continue
		}
		nct, nnonce, nversion, err := newBox.Seal(plain, newAAD)
		if err != nil {
			return fmt.Errorf("rekey: seal snapshot %s: %w", id, err)
		}
		sealed, sealErr := encodeSealedRef(nct, nnonce, nversion)
		if sealErr != nil {
			return fmt.Errorf("rekey: encode snapshot %s: %w", id, sealErr)
		}
		updates = append(updates, upd{tenantID, id, sealed})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("rekey: iterate snapshots: %w", err)
	}
	for _, u := range updates {
		if _, err := st.Pool().Exec(ctx,
			`UPDATE source_snapshots SET content_ref=$1 WHERE tenant_id=$2 AND id=$3`,
			u.ref, u.tenantID, u.id); err != nil {
			return fmt.Errorf("rekey: update snapshot %s: %w", u.id, err)
		}
		res.Snapshots++
	}
	return nil
}

func rekeyTOTP(ctx context.Context, st *store.Store, oldBox, newBox *secret.Box, res *Result) error {
	var raw string
	err := st.Pool().QueryRow(ctx,
		`SELECT COALESCE(totp_secret_enc, '') FROM system_settings WHERE id = 1`).Scan(&raw)
	if err != nil {
		// A fresh install has no settings row yet.
		res.Skipped++
		return nil
	}
	if raw == "" {
		res.Skipped++
		return nil
	}
	ct, nonce, version, err := decodeEnvelope(raw)
	if err != nil {
		res.Skipped++
		return nil
	}
	plain, err := oldBox.Open(ct, nonce, []byte(legacyTOTPLabel), version)
	if err != nil {
		if _, newErr := newBox.Open(ct, nonce, []byte(currentTOTPLabel), version); newErr == nil {
			res.AlreadyCurrent++
			return nil
		}
		res.Undecryptable++
		res.UndecryptableIDs = append(res.UndecryptableIDs, "totp")
		return nil
	}
	nct, nnonce, nversion, err := newBox.Seal(plain, []byte(currentTOTPLabel))
	if err != nil {
		return fmt.Errorf("rekey: seal totp secret: %w", err)
	}
	encoded, err := encodeEnvelope(nct, nnonce, nversion)
	if err != nil {
		return fmt.Errorf("rekey: encode totp secret: %w", err)
	}
	if _, err := st.Pool().Exec(ctx,
		`UPDATE system_settings SET totp_secret_enc=$1 WHERE id = 1`, encoded); err != nil {
		return fmt.Errorf("rekey: update totp secret: %w", err)
	}
	res.TOTPSecrets++
	return nil
}

// decodeSealedRef parses the "sealed:v1:<base64 json>" snapshot envelope.
func decodeSealedRef(ref string) (ciphertext, nonce []byte, version int, err error) {
	const prefix = "sealed:v1:"
	if !strings.HasPrefix(ref, prefix) {
		return nil, nil, 0, fmt.Errorf("rekey: not a sealed ref")
	}
	raw, err := base64.StdEncoding.DecodeString(ref[len(prefix):])
	if err != nil {
		return nil, nil, 0, err
	}
	return decodeEnvelope(string(raw))
}

func encodeSealedRef(ciphertext, nonce []byte, version int) (string, error) {
	raw, err := encodeEnvelope(ciphertext, nonce, version)
	if err != nil {
		return "", err
	}
	return "sealed:v1:" + base64.StdEncoding.EncodeToString([]byte(raw)), nil
}
