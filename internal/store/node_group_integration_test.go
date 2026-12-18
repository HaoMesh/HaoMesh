package store

import (
	"context"
	"testing"
	"time"

	"haomesh/internal/model"
)

func TestNodeGroupIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Node groups")
	defer cleanup()
	nodeA := insertPoolTestNode(t, s, scope.TenantID, "group-a.example.com", "Group A", "private", "T1", "good", true, false, nil)
	nodeB := insertPoolTestNode(t, s, scope.TenantID, "group-b.example.com", "Group B", "private", "T1", "good", true, false, nil)

	repo := NewNodeGroupRepository(s)
	group, err := repo.Create(ctx, scope, model.CreateNodeGroupInput{Name: "Tokyo", Color: "blue"})
	if err != nil {
		t.Fatal(err)
	}
	if group.NodeCount != 0 {
		t.Fatalf("new group node count = %d", group.NodeCount)
	}
	added, err := repo.AddMembers(ctx, scope, group.ID, []string{nodeA, nodeB})
	if err != nil || added != 2 {
		t.Fatalf("add members = %d, %v", added, err)
	}
	groups, err := repo.List(ctx, scope)
	if err != nil || len(groups) != 1 || groups[0].NodeCount != 2 {
		t.Fatalf("list groups = %+v, %v", groups, err)
	}
	members, err := repo.ListMemberIDs(ctx, scope, group.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("members = %v, %v", members, err)
	}
	if _, err := repo.Create(ctx, scope, model.CreateNodeGroupInput{Name: "tokyo"}); err == nil {
		t.Fatal("duplicate group name succeeded")
	}
	if err := repo.Delete(ctx, scope, group.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.List(ctx, scope); err != nil {
		t.Fatal(err)
	}
}
