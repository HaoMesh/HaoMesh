package runtime

import (
	"fmt"
	"net"
	"strings"
	"testing"
)

func TestBufferKeepsTail(t *testing.T) {
	b := NewBuffer(5)
	if _, err := b.Write([]byte("abcdefgh")); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "defgh" {
		t.Fatalf("tail = %q, want %q", got, "defgh")
	}
}

func TestFreeLoopbackPortIsUsable(t *testing.T) {
	port, err := FreeLoopbackPort()
	if err != nil {
		t.Fatal(err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("port = %d", port)
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("allocated port %d is not bindable: %v", port, err)
	}
	defer listener.Close()
}

func TestRandomHex(t *testing.T) {
	first, err := RandomHex(24)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RandomHex(24)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 48 || strings.ContainsAny(first, "\n ") {
		t.Fatalf("hex = %q", first)
	}
	if first == second {
		t.Fatal("two random secrets are equal")
	}
}

func TestSafeEnvExcludesSecrets(t *testing.T) {
	t.Setenv("NODEHUB_TEST_SECRET", "should-not-leak")
	for _, entry := range SafeEnv() {
		if strings.HasPrefix(entry, "NODEHUB_TEST_SECRET=") {
			t.Fatal("SafeEnv leaked an arbitrary environment variable")
		}
	}
}
