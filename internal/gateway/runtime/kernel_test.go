package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestKernelCommandEmbedded(t *testing.T) {
	cmd, err := kernelCommand(context.Background(), Config{MihomoBin: EmbeddedKernel}, "/work", "/work/config.yaml", true)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != exe {
		t.Fatalf("embedded command path = %q, want own executable %q", cmd.Path, exe)
	}
	want := []string{exe, "kernel", "-t", "-d", "/work", "-f", "/work/config.yaml"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("args = %v, want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, cmd.Args[i], want[i])
		}
	}
}

func TestKernelCommandExternal(t *testing.T) {
	cmd, err := kernelCommand(context.Background(), Config{MihomoBin: filepath.Join("bin", "mihomo")}, "/work", "/work/config.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != filepath.Join("bin", "mihomo") {
		t.Fatalf("external command path = %q", cmd.Path)
	}
	want := []string{cmd.Path, "-d", "/work", "-f", "/work/config.yaml"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("args = %v, want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, cmd.Args[i], want[i])
		}
	}
}

func TestIsEmbeddedKernel(t *testing.T) {
	for _, value := range []string{"", "embedded", "Embedded", " EMBEDDED "} {
		if !isEmbeddedKernel(value) {
			t.Fatalf("isEmbeddedKernel(%q) = false", value)
		}
	}
	for _, value := range []string{"mihomo", "bin/engines/mihomo.exe"} {
		if isEmbeddedKernel(value) {
			t.Fatalf("isEmbeddedKernel(%q) = true", value)
		}
	}
}
