package secret

import (
	"bytes"
	"errors"
	"testing"
)

func TestSealOpenRoundTrip(t *testing.T) {
	box, err := New([]byte("test-key-material"))
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte(`{"method":"aes-256-gcm","password":"s3cret"}`)
	aad := NodeAssociatedData("tenant-a", "node-1")

	ciphertext, nonce, version, err := box.Seal(plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Fatalf("version = %d, want 1", version)
	}
	if len(nonce) != 12 {
		t.Fatalf("nonce length = %d, want 12", len(nonce))
	}
	if bytes.Contains(ciphertext, plaintext) {
		t.Fatal("ciphertext contains plaintext")
	}

	got, err := box.Open(ciphertext, nonce, aad, version)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("open = %q, want %q", got, plaintext)
	}
}

func TestSealUsesFreshNonce(t *testing.T) {
	box, err := New([]byte("test-key-material"))
	if err != nil {
		t.Fatal(err)
	}
	aad := NodeAssociatedData("tenant-a", "node-1")
	ct1, nonce1, _, err := box.Seal([]byte("same"), aad)
	if err != nil {
		t.Fatal(err)
	}
	ct2, nonce2, _, err := box.Seal([]byte("same"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(nonce1, nonce2) {
		t.Fatal("nonce was reused")
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatal("ciphertext repeated for identical input")
	}
}

func TestOpenRejectsDifferentAssociatedData(t *testing.T) {
	box, err := New([]byte("test-key-material"))
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, nonce, version, err := box.Seal([]byte("credentials"), NodeAssociatedData("tenant-a", "node-1"))
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string][]byte{
		"other node":   NodeAssociatedData("tenant-a", "node-2"),
		"other tenant": NodeAssociatedData("tenant-b", "node-1"),
		"no aad":       nil,
	}
	for name, aad := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := box.Open(ciphertext, nonce, aad, version); !errors.Is(err, ErrDecrypt) {
				t.Fatalf("open error = %v, want ErrDecrypt", err)
			}
		})
	}
}

func TestOpenRejectsTamperedCiphertextAndNonce(t *testing.T) {
	box, err := New([]byte("test-key-material"))
	if err != nil {
		t.Fatal(err)
	}
	aad := NodeAssociatedData("tenant-a", "node-1")
	ciphertext, nonce, version, err := box.Seal([]byte("credentials"), aad)
	if err != nil {
		t.Fatal(err)
	}

	tamperedCT := bytes.Clone(ciphertext)
	tamperedCT[0] ^= 0xff
	if _, err := box.Open(tamperedCT, nonce, aad, version); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tampered ciphertext error = %v, want ErrDecrypt", err)
	}

	tamperedNonce := bytes.Clone(nonce)
	tamperedNonce[0] ^= 0xff
	if _, err := box.Open(ciphertext, tamperedNonce, aad, version); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tampered nonce error = %v, want ErrDecrypt", err)
	}

	if _, err := box.Open(ciphertext, nonce[:len(nonce)-1], aad, version); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("short nonce error = %v, want ErrDecrypt", err)
	}
	if _, err := box.Open(nil, nonce, aad, version); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("empty ciphertext error = %v, want ErrDecrypt", err)
	}
}

func TestOpenRejectsWrongKey(t *testing.T) {
	box1, err := New([]byte("key-one"))
	if err != nil {
		t.Fatal(err)
	}
	box2, err := New([]byte("key-two"))
	if err != nil {
		t.Fatal(err)
	}
	aad := NodeAssociatedData("tenant-a", "node-1")
	ciphertext, nonce, version, err := box1.Seal([]byte("credentials"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := box2.Open(ciphertext, nonce, aad, version); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key error = %v, want ErrDecrypt", err)
	}
}

func TestKeyVersionRotation(t *testing.T) {
	v1, err := NewWithKeyVersion([]byte("key-one"), 1)
	if err != nil {
		t.Fatal(err)
	}
	aad := NodeAssociatedData("tenant-a", "node-1")
	oldCiphertext, oldNonce, oldVersion, err := v1.Seal([]byte("old"), aad)
	if err != nil {
		t.Fatal(err)
	}

	v2, err := NewWithKeyVersion([]byte("key-two"), 2)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Version() != 2 {
		t.Fatalf("version = %d, want 2", v2.Version())
	}

	// A box without the old key version cannot guess it.
	if _, err := v2.Open(oldCiphertext, oldNonce, aad, oldVersion); !errors.Is(err, ErrUnknownKeyVersion) {
		t.Fatalf("unknown version error = %v, want ErrUnknownKeyVersion", err)
	}
	// Unknown versions are also rejected even with the right material.
	if _, err := v1.Open(oldCiphertext, oldNonce, aad, 99); !errors.Is(err, ErrUnknownKeyVersion) {
		t.Fatalf("unknown version 99 error = %v, want ErrUnknownKeyVersion", err)
	}

	// Adding the old version enables decryption while Seal keeps using v2.
	if err := v2.AddKeyVersion(1, []byte("key-one")); err != nil {
		t.Fatal(err)
	}
	got, err := v2.Open(oldCiphertext, oldNonce, aad, oldVersion)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old" {
		t.Fatalf("open old = %q", got)
	}
	newCiphertext, newNonce, newVersion, err := v2.Seal([]byte("new"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if newVersion != 2 {
		t.Fatalf("seal version = %d, want 2", newVersion)
	}
	// The same key material under a different version must not authenticate.
	if _, err := v2.Open(newCiphertext, newNonce, aad, 1); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("cross-version error = %v, want ErrDecrypt", err)
	}
}

func TestNewRejectsInvalidInput(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("empty key material was accepted")
	}
	if _, err := NewWithKeyVersion([]byte("key"), 0); err == nil {
		t.Fatal("zero key version was accepted")
	}
	box, err := New([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := box.AddKeyVersion(1, []byte("other")); err == nil {
		t.Fatal("duplicate key version was accepted")
	}
	if err := box.AddKeyVersion(2, nil); err == nil {
		t.Fatal("empty rotation key was accepted")
	}
}
