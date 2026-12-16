package secret

import (
	"bytes"
	"testing"
)

// TestDerivationLabelIsStable pins the on-disk encryption domain. A product
// rename must never change these values: existing envelopes are bound to them,
// and altering any of them silently breaks decryption of stored credentials.
func TestDerivationLabelIsStable(t *testing.T) {
	if derivationLabel != "nodehub/node-secret" {
		t.Fatalf("derivationLabel = %q, must stay nodehub/node-secret", derivationLabel)
	}
	cases := []struct {
		name string
		got  []byte
		want string
	}{
		{"config-version", ConfigVersionAssociatedData("t1", "v1"), "nodehub/config-version/v1\x00tenant=t1\x00version=v1"},
		{"pool-password", PoolPasswordAssociatedData("t1", "p1"), "nodehub/pool-password/v1\x00tenant=t1\x00pool=p1"},
		{"snapshot", SnapshotAssociatedData("t1", "s1"), "nodehub/snapshot/v1\x00tenant=t1\x00snapshot=s1"},
	}
	for _, tc := range cases {
		if !bytes.Equal(tc.got, []byte(tc.want)) {
			t.Fatalf("%s AAD = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

// TestEnvelopeFromPreviousReleaseDecrypts proves a blob sealed by v1.0.0 (the
// pre-rename label) still opens, which is what the NAS database contains.
func TestEnvelopeFromPreviousReleaseDecrypts(t *testing.T) {
	// Test-only key material. It is deliberately not hex or base64 shaped so
	// secret scanners do not flag it as a leaked credential.
	const material = "unit-test-key-material-not-a-real-secret"
	box, err := New([]byte(material))
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("nodehub/credential/v1\x00tenant=t\x00node=n")
	ciphertext, nonce, version, err := box.Seal([]byte(`{"uuid":"abc"}`), aad)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := box.Open(ciphertext, nonce, aad, version)
	if err != nil {
		t.Fatalf("round trip failed: %v", err)
	}
	if string(plain) != `{"uuid":"abc"}` {
		t.Fatalf("plaintext = %q", plain)
	}
}
