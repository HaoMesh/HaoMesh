package store

import (
	"context"
	"testing"
	"time"

	"haomesh/internal/model"
)

func TestMemberAdminIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Member admin")
	defer cleanup()
	repo := NewMemberAdminRepository(s)
	email := "member-" + scope.TenantID[:8] + "@example.com"
	member, err := repo.Create(ctx, scope, email, "Member One", model.MemberRoleMember, "hash")
	if err != nil {
		t.Fatal(err)
	}
	if member.Role != model.MemberRoleMember || member.Status != model.MemberStatusActive {
		t.Fatalf("created member = %+v", member)
	}
	members, err := repo.List(ctx, scope)
	if err != nil || len(members) != 1 || members[0].Email != email {
		t.Fatalf("list = %+v err=%v", members, err)
	}
	role := model.MemberRoleAdmin
	status := model.MemberStatusDisabled
	updated, err := repo.Update(ctx, scope, member.UserID, &role, &status)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Role != role || updated.Status != status {
		t.Fatalf("updated = %+v", updated)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM tenant_members WHERE user_id=$1`, member.UserID)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, member.UserID)
	})
	if _, err := repo.Create(ctx, scope, email, "", model.MemberRoleMember, "hash"); err == nil {
		t.Fatal("duplicate member create succeeded")
	}
	if err := repo.Delete(ctx, scope, member.UserID); err != nil {
		t.Fatal(err)
	}
	left, err := repo.List(ctx, scope)
	if err != nil || len(left) != 0 {
		t.Fatalf("after delete list = %+v err=%v", left, err)
	}
}

func TestMemberAdminLastOwnerGuard(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	scope, cleanup := newPoolTestTenant(t, s, "Member owner guard")
	defer cleanup()
	repo := NewMemberAdminRepository(s)
	email := "owner-" + scope.TenantID[:8] + "@example.com"
	owner, err := repo.Create(ctx, scope, email, "Owner One", model.MemberRoleOwner, "hash")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM tenant_members WHERE user_id=$1`, owner.UserID)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, owner.UserID)
	})
	memberRole := model.MemberRoleMember
	if _, err := repo.Update(ctx, scope, owner.UserID, &memberRole, nil); err == nil {
		t.Fatal("demoting the last owner succeeded")
	}
	disabled := model.MemberStatusDisabled
	if _, err := repo.Update(ctx, scope, owner.UserID, nil, &disabled); err == nil {
		t.Fatal("disabling the last owner succeeded")
	}
}
