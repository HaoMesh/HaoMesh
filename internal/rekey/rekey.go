// Package rekey migrates encrypted envelopes from the pre-rename
// "nodehub/*" crypto domain to the current "haomesh/*" domain.
//
// The HaoMesh rename changed the HKDF derivation label and the associated-data
// labels used by internal/secret, internal/pool and the TOTP seal. Existing
// ciphertext was sealed under the old labels, so it must be opened with them
// once and re-sealed with the new ones. This is a one-shot data migration, not
// a compatibility path: after it runs, only the new labels are used.
package rekey

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"haomesh/internal/store"
)

// Legacy labels. They are intentionally hard-coded here (and nowhere else) so
// the production code carries no permanent aliases.
const (
	legacyDerivationLabel    = "nodehub/node-secret"
	legacyConfigVersionLabel = "nodehub/config-version/v1"
	legacyPoolPasswordLabel  = "nodehub/pool-password/v1"
	legacySnapshotLabel      = "nodehub/snapshot/v1"
	legacyTOTPLabel          = "nodehub/system/totp"
	currentTOTPLabel         = "haomesh/system/totp"
)

// Result summarises a rekey run.
type Result struct {
	NodeSecrets      int
	ConfigVersions   int
	PoolPasswords    int
	Snapshots        int
	TOTPSecrets      int
	PoolsReissued    int
	AlreadyCurrent   int
	Undecryptable    int
	Skipped          int
	UndecryptableIDs []string
}

func (r Result) String() string {
	return fmt.Sprintf(
		"node_secrets=%d config_versions=%d pool_passwords=%d snapshots=%d totp=%d pools_rewritten=%d already_current=%d undecryptable=%d skipped=%d",
		r.NodeSecrets, r.ConfigVersions, r.PoolPasswords, r.Snapshots, r.TOTPSecrets,
		r.PoolsReissued, r.AlreadyCurrent, r.Undecryptable, r.Skipped)
}

// Run migrates every encrypted envelope in the database.
func Run(ctx context.Context, st *store.Store, keyMaterial []byte) (Result, error) {
	var res Result
	if st == nil {
		return res, fmt.Errorf("rekey: nil store")
	}
	if len(keyMaterial) == 0 {
		return res, fmt.Errorf("rekey: key material is required")
	}
	oldBox, err := legacyBox(keyMaterial)
	if err != nil {
		return res, err
	}
	newBox, err := currentBox(keyMaterial)
	if err != nil {
		return res, err
	}
	if err := rekeyNodeSecrets(ctx, st, oldBox, newBox, &res); err != nil {
		return res, err
	}
	if err := rekeyConfigVersions(ctx, st, oldBox, newBox, &res); err != nil {
		return res, err
	}
	if err := rekeyPoolPasswords(ctx, st, oldBox, newBox, &res); err != nil {
		return res, err
	}
	if err := rekeySnapshots(ctx, st, oldBox, newBox, &res); err != nil {
		return res, err
	}
	if err := rekeyTOTP(ctx, st, oldBox, newBox, &res); err != nil {
		return res, err
	}
	return res, nil
}

// totpPayload mirrors the stored TOTP envelope shape.
type totpPayload struct {
	V int    `json:"v"`
	N string `json:"n"`
	C string `json:"c"`
}

func decodeEnvelope(raw string) (ciphertext, nonce []byte, version int, err error) {
	var p totpPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, nil, 0, err
	}
	nonce, err = base64.StdEncoding.DecodeString(p.N)
	if err != nil {
		return nil, nil, 0, err
	}
	ciphertext, err = base64.StdEncoding.DecodeString(p.C)
	if err != nil {
		return nil, nil, 0, err
	}
	return ciphertext, nonce, p.V, nil
}

func encodeEnvelope(ciphertext, nonce []byte, version int) (string, error) {
	raw, err := json.Marshal(totpPayload{
		V: version,
		N: base64.StdEncoding.EncodeToString(nonce),
		C: base64.StdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
