package storeadapter

import (
	"testing"

	gwruntime "nodehub/internal/gateway/runtime"
	"nodehub/internal/store"
)

func TestRuntimeConstantsMatchStore(t *testing.T) {
	if gwruntime.ResourceTypePool != store.RuntimeResourcePool {
		t.Fatalf("resource type %q != %q", gwruntime.ResourceTypePool, store.RuntimeResourcePool)
	}
	if gwruntime.StatusPending != store.RuntimeStatusPending {
		t.Fatalf("pending status %q != %q", gwruntime.StatusPending, store.RuntimeStatusPending)
	}
	if gwruntime.ActionStop != store.RuntimeActionStop {
		t.Fatalf("stop action %q != %q", gwruntime.ActionStop, store.RuntimeActionStop)
	}
}

func TestBindingMapping(t *testing.T) {
	in := store.RuntimeBinding{
		ID:              "binding-1",
		TenantID:        "tenant-1",
		ResourceType:    store.RuntimeResourcePool,
		ResourceID:      "pool-1",
		ConfigVersionID: "version-1",
		DesiredAction:   store.RuntimeActionApply,
		Status:          store.RuntimeStatusPending,
	}
	out := toBinding(in)
	if out != (gwruntime.Binding{
		ID:              in.ID,
		TenantID:        in.TenantID,
		ResourceType:    in.ResourceType,
		ResourceID:      in.ResourceID,
		ConfigVersionID: in.ConfigVersionID,
		DesiredAction:   in.DesiredAction,
		Status:          in.Status,
	}) {
		t.Fatalf("binding = %+v", out)
	}
}
