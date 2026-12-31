package application

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	userssvc "mfncanvas/internal/modules/users/service"
)

func TestUserGroupResolutionFailsClosedOnMembershipDatabaseFailure(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	user := usersdto.User{
		ID: "u-group-db-failure", Username: "group-failure", Role: usersdto.UserRoleUser,
		Status: usersdto.UserStatusActive, UserGroup: usersdto.DefaultUserGroupCode,
		CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339),
	}
	row := usersmodel.User(user)
	if err := store.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	readMembership := func(db *gorm.DB, userID string, at time.Time) (string, string, bool, error) {
		var count int64
		if err := db.Table("payment_orders").Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return "", "", false, err
		}
		return "", "", false, nil
	}
	svc := New(store, Deps{ActiveMembership: readMembership})
	if err := store.Exec("DROP TABLE payment_orders").Error; err != nil {
		t.Fatalf("drop payment_orders: %v", err)
	}

	if _, _, err := svc.EffectiveGroupCodeForUserID(store, user.ID, now); err == nil {
		t.Fatal("effective group must fail closed on membership read failure instead of base group")
	}
	if _, err := svc.GroupAccessForUser(store, user.ID); err == nil {
		t.Fatal("group access must fail closed on membership read failure")
	}
	if _, err := svc.PublicUserGroupForUser(store, user); err == nil {
		t.Fatal("public group projection must fail closed on membership read failure")
	}
	if _, err := ResolvePublicUserGroup(store, user, now, readMembership); err == nil {
		t.Fatal("resolved public group must fail closed on membership read failure")
	}
	if err := svc.RequireUserChannelAccess(user, "channel-1", false); err == nil {
		t.Fatal("channel access must fail closed on membership read failure")
	}
}

func TestUserGroupResolutionPropagatesResolverError(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	user := usersdto.User{ID: "u-resolver-error", UserGroup: "basic"}
	readErr := errors.New("payment membership backend unavailable")
	resolver := func(*gorm.DB, string, time.Time) (string, string, bool, error) {
		return "", "", false, readErr
	}
	if _, _, err := EffectiveUserGroupCodeWith(nil, user, now, resolver); !errors.Is(err, readErr) {
		t.Fatalf("resolver error = %v, want %v", err, readErr)
	}
	if _, err := ResolvePublicUserGroup(nil, user, now, resolver); !errors.Is(err, readErr) {
		t.Fatalf("public group resolver error = %v, want %v", err, readErr)
	}
	// 活跃会员查询依赖为 nil 时必须 fail-closed 报错，禁止静默降级到基础组。
	if _, _, err := EffectiveUserGroupCodeWith(nil, user, now, nil); err == nil {
		t.Fatal("EffectiveUserGroupCodeWith(nil) must fail closed")
	}
}

func TestDeleteUserGroupFailsClosedWhenMembershipDepsMissing(t *testing.T) {
	store := testdb.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-nil-deps", Role: string(usersdto.UserRoleAdmin)}
	noDepsSvc := New(store, Deps{})
	group, err := noDepsSvc.CreateUserGroup(admin, userssvc.UserGroupRequest{
		Code: "vip-nil-deps", Name: "缺少依赖组", RatioBasisPoints: 10000,
	})
	if err != nil {
		t.Fatalf("CreateUserGroup: %v", err)
	}
	if err := noDepsSvc.DeleteUserGroup(admin, group.ID); err == nil {
		t.Fatal("DeleteUserGroup with nil CountMembershipProductsByGroup must fail closed")
	}
	partialSvc := New(store, Deps{
		CountMembershipProductsByGroup: func(*gorm.DB, string) (int64, error) { return 0, nil },
	})
	if err := partialSvc.DeleteUserGroup(admin, group.ID); err == nil {
		t.Fatal("DeleteUserGroup with nil CountActiveMembershipPaymentOrdersByGroup must fail closed")
	}
	fullSvc := New(store, Deps{
		CountMembershipProductsByGroup:            func(*gorm.DB, string) (int64, error) { return 0, nil },
		CountActiveMembershipPaymentOrdersByGroup: func(*gorm.DB, string, time.Time) (int64, error) { return 0, nil },
	})
	if err := fullSvc.DeleteUserGroup(admin, group.ID); err != nil {
		t.Fatalf("DeleteUserGroup with explicit deps should succeed: %v", err)
	}
}
