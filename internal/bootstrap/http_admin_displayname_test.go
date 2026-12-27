package bootstrap

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	authapp "mfncanvas/internal/modules/auth/application"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// TestAdminUserListAndDetailExposeUpdatedDisplayNameAndSearchByNickname 验证 RC-15：
// 用户修改展示昵称后，管理端列表、详情（均走唯一映射 adminUserViewFromAccount）都包含最新 displayName，且按昵称关键字可搜到。
func TestAdminUserListAndDetailExposeUpdatedDisplayNameAndSearchByNickname(t *testing.T) {
	db := testdb.OpenTestDB(t)
	authSvc := authapp.New(db, authapp.Deps{Credits: func(*gorm.DB, string) (float64, error) { return 0, nil }})
	usersSvc := usersapp.New(db, usersapp.Deps{
		BatchAdminCreditAccounts: func(*gorm.DB, []string) (map[string]usersdto.AdminCreditAccount, error) {
			return map[string]usersdto.AdminCreditAccount{}, nil
		},
	})

	ctx := context.Background()
	user, err := authSvc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username:  "creator_login_01",
		Phone:     "13800138123",
		Role:      userssvc.AuthRoleUser,
		Status:    userssvc.AuthStatusActive,
		UserGroup: userssvc.DefaultUserGroupCode,
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	// 用户自助修改展示昵称。
	const newNickname = "星河视觉工作室"
	updated, err := authSvc.UpdateProfile(ctx, user.ID, newNickname)
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if updated.DisplayName != newNickname {
		t.Fatalf("UpdateProfile displayName=%q, want %q", updated.DisplayName, newNickname)
	}

	// 1. 管理端列表按昵称搜索命中，且唯一映射透传 displayName。
	adminActor := userprincipal.Actor{ID: "admin-1", Role: "admin"}
	listRes, err := usersSvc.AdminListUsers(adminActor, kernel.Query{Keyword: "星河视觉", Page: 1, PageSize: 20}, "", "")
	if err != nil {
		t.Fatalf("AdminListUsers: %v", err)
	}
	if listRes.Total != 1 || len(listRes.Items) != 1 {
		t.Fatalf("expected 1 user matched by displayName, got total=%d len=%d", listRes.Total, len(listRes.Items))
	}
	listView := adminUserViewFromAccount(userssvc.AuthAccountFromModel(listRes.Items[0].User), nil)
	if listView.ID != user.ID || listView.DisplayName != newNickname || listView.Username != "creator_login_01" {
		t.Fatalf("unexpected list AdminUserView: %+v", listView)
	}

	// 2. 管理端详情适配器复用同一映射，返回最新 displayName。
	detailAdapter := adminDetailUsersAdapter{store: db, users: usersSvc}
	detailView, ok, err := detailAdapter.GetUser(user.ID)
	if err != nil || !ok {
		t.Fatalf("detailAdapter.GetUser ok=%v err=%v", ok, err)
	}
	if detailView.DisplayName != newNickname || detailView.Username != "creator_login_01" {
		t.Fatalf("unexpected detail AdminUserView: %+v", detailView)
	}
}
