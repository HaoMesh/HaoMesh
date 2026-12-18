package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsEmbeddedKernel(t *testing.T) {
	for _, value := range []string{"", "embedded", "Embedded", " EMBEDDED "} {
		if !IsEmbeddedKernel(value) {
			t.Fatalf("IsEmbeddedKernel(%q) = false", value)
		}
	}
	for _, value := range []string{"mihomo", filepath.Join("bin", "mihomo.exe")} {
		if IsEmbeddedKernel(value) {
			t.Fatalf("IsEmbeddedKernel(%q) = true", value)
		}
	}
}

func TestResolveBinaryEmbedded(t *testing.T) {
	exe, args, err := resolveBinary("embedded")
	if err != nil {
		t.Fatal(err)
	}
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if exe != own {
		t.Fatalf("resolveBinary(embedded) = %q, want %q", exe, own)
	}
	if len(args) != 1 || args[0] != "kernel" {
		t.Fatalf("prefix args = %v, want [kernel]", args)
	}
}

func TestResolveBinaryExternal(t *testing.T) {
	exe, args, err := resolveBinary(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if exe != os.Args[0] {
		t.Fatalf("resolveBinary(external) = %q, want %q", exe, os.Args[0])
	}
	if len(args) != 0 {
		t.Fatalf("prefix args = %v, want none", args)
	}
}
