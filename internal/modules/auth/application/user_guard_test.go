package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	authmodel "mfncanvas/internal/modules/auth/model"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestSaveUserAndDeleteUserGuardsAndSelectiveRevoke(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{})

	admin, err := svc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
		Username: "root-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	member, err := svc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		Username: "member-one", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create member: %v", err)
	}

	// 写入两条活跃会话，验证普通编辑不吊销会话、改密/禁用才吊销。
	now := kernel.Now()
	expiresAt := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if err := store.Create(&authmodel.UserSession{
		ID: "sess-member", UserID: member.ID, RefreshTokenHash: "hash-1", ExpiresAt: expiresAt, CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed session: %v", err)
	}

	// 普通编辑用户名不应吊销会话。
	if _, err := svc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: "member-renamed", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, ""); err != nil {
		t.Fatalf("ordinary edit: %v", err)
	}
	var sess authmodel.UserSession
	if err := store.First(&sess, "id = ?", "sess-member").Error; err != nil {
		t.Fatalf("reload session: %v", err)
	}
	if sess.RevokedAt != "" {
		t.Fatalf("ordinary edit must not revoke session, got revoked_at=%q", sess.RevokedAt)
	}

	// 不存在的用户组必须返回 400 业务错误。
	if _, err := svc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: "member-renamed", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "nonexistent-group",
	}, ""); err == nil {
		t.Fatal("nonexistent user group must fail")
	}

	// 修改密码必须吊销会话。
	if _, err := svc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: "member-renamed", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "NewSecret12345!"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if err := store.First(&sess, "id = ?", "sess-member").Error; err != nil {
		t.Fatalf("reload session after pwd: %v", err)
	}
	if sess.RevokedAt == "" {
		t.Fatal("password change must revoke session")
	}

	// 管理员不能禁用自己、不能降级自己、不能删除自己。
	if _, err := svc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		ID: admin.ID, Username: admin.Username, Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, ""); err == nil {
		t.Fatal("admin disabling self must fail")
	}
	if _, err := svc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		ID: admin.ID, Username: admin.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, ""); err == nil {
		t.Fatal("admin demoting self must fail")
	}
	if err := svc.DeleteUser(context.Background(), nil, admin.ID, admin.ID); err == nil {
		t.Fatal("admin deleting self must fail")
	}

	// 即使由其他操作者执行，也不能把系统最后一个可用管理员删除或降级。
	if _, err := svc.SaveUser(context.Background(), nil, "other-actor", userssvc.AuthAccount{
		ID: admin.ID, Username: admin.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, ""); err == nil {
		t.Fatal("demoting last active admin must fail")
	}
	if err := svc.DeleteUser(context.Background(), nil, "other-actor", admin.ID); err == nil {
		t.Fatal("deleting last active admin must fail")
	}
}

func TestApplyMembershipPreservesBaseUserGroup(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := kernel.Now()
	if err := store.Create(&usersdto.User{
		ID: "u-base-group", Username: "partner-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive,
		UserGroup: "partner", CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	endsAt := time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339)
	if err := userssvc.ApplyMembership(store, "u-base-group", endsAt, now); err != nil {
		t.Fatalf("ApplyMembership: %v", err)
	}
	var updated usersdto.User
	if err := store.First(&updated, "id = ?", "u-base-group").Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if updated.UserGroup != "partner" {
		t.Fatalf("expected base user_group to remain 'partner', got %q", updated.UserGroup)
	}
	if updated.MembershipUntil != endsAt {
		t.Fatalf("expected membership_until=%q, got %q", endsAt, updated.MembershipUntil)
	}
}
