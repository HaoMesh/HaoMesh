package store

import (
	"context"
	"testing"
	"time"
)

func TestShareDeviceBindingIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Share devices")
	defer cleanup()

	shareRepo := NewShareRepository(s)
	sh, err := shareRepo.Create(ctx, scope, CreateShareInput{
		Name: "devices", Expression: "enabled:true", Format: "clash", TokenHash: testTokenHash(), MaxNodes: 10, AllowPaid: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewShareDeviceRepository(s)
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	other := "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	if allowed, err := repo.DeviceAllowed(ctx, scope, sh.ID, other); err != nil || !allowed {
		t.Fatalf("empty allowlist allowed=%v err=%v", allowed, err)
	}
	if err := repo.Add(ctx, scope, sh.ID, hash, "laptop"); err != nil {
		t.Fatal(err)
	}
	if allowed, err := repo.DeviceAllowed(ctx, scope, sh.ID, hash); err != nil || !allowed {
		t.Fatalf("bound device allowed=%v err=%v", allowed, err)
	}
	if allowed, err := repo.DeviceAllowed(ctx, scope, sh.ID, other); err != nil || allowed {
		t.Fatalf("unbound device allowed=%v err=%v", allowed, err)
	}
	list, err := repo.List(ctx, scope, sh.ID)
	if err != nil || len(list) != 1 || list[0].Label != "laptop" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if err := repo.Delete(ctx, scope, sh.ID, hash); err != nil {
		t.Fatal(err)
	}
	if allowed, err := repo.DeviceAllowed(ctx, scope, sh.ID, other); err != nil || !allowed {
		t.Fatalf("after delete allowed=%v err=%v", allowed, err)
	}
}
