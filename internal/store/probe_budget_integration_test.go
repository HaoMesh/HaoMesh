package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestProbeBudgetReserveIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tenantID := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: tenantID, Name: "Budget Test", Slug: "budget-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	scope := TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := NewSourceRepository(s).Create(ctx, scope, Source{
		Name: "budget-source", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	budget := NewProbeBudgetRepository(s)

	ok, err := budget.Reserve(ctx, scope, source.ID, 2000, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("first reservation above the source limit was accepted")
	}

	ok, err = budget.Reserve(ctx, scope, source.ID, 600, 1000, 0)
	if err != nil || !ok {
		t.Fatalf("first reserve = %t, %v", ok, err)
	}
	ok, err = budget.Reserve(ctx, scope, source.ID, 600, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("source limit was exceeded")
	}
	sourceBytes, globalBytes, err := budget.Usage(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sourceBytes != 600 || globalBytes != 600 {
		t.Fatalf("usage = %d/%d, want 600/600", sourceBytes, globalBytes)
	}

	// A failed global reservation must roll back the source ledger.
	ok, err = budget.Reserve(ctx, scope, source.ID, 400, 0, 1000)
	if err != nil || !ok {
		t.Fatalf("global headroom reserve = %t, %v", ok, err)
	}
	ok, err = budget.Reserve(ctx, scope, source.ID, 100, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("global limit was exceeded")
	}
	sourceBytes, globalBytes, err = budget.Usage(ctx, scope, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sourceBytes != 1000 || globalBytes != 1000 {
		t.Fatalf("rolled-back usage = %d/%d, want 1000/1000", sourceBytes, globalBytes)
	}

	// Unattributed nodes still charge the global ledger.
	ok, err = budget.Reserve(ctx, scope, "", 1, 0, 0)
	if err != nil || !ok {
		t.Fatalf("unattributed reserve = %t, %v", ok, err)
	}
}
