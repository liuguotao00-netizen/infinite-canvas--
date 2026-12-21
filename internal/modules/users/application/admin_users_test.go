package application

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
)

func TestAdminListUsersAndBulkDisable(t *testing.T) {
	store := database.OpenTestDB(t)
	revoked := []string{}
	cleared := []string{}
	svc := New(store, Deps{
		AdminCreditAccount: func(_ *gorm.DB, userID string) (dto.AdminCreditAccount, error) {
			return dto.AdminCreditAccount{AvailableMicrocredits: 10}, nil
		},
		RevokeUserSessions: func(_ context.Context, _ *gorm.DB, userID string) error {
			revoked = append(revoked, userID)
			return nil
		},
		ClearSessionCache: func(_ context.Context, userID string) error {
			cleared = append(cleared, userID)
			return nil
		},
	})
	admin := dto.User{ID: "admin-1", Username: "admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, Password: "secret"}
	target := dto.User{ID: "user-1", Username: "target", Role: dto.UserRoleUser, Status: dto.UserStatusActive}
	if _, err := repository.NewStore(store).SaveUser(admin); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.NewStore(store).SaveUser(target); err != nil {
		t.Fatal(err)
	}
	list, err := svc.AdminListUsers(dto.Actor{ID: "admin-1", Role: "admin"}, kernel.Query{Page: 1, PageSize: 10}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 2 {
		t.Fatalf("total=%d", list.Total)
	}
	for _, item := range list.Items {
		if item.CreditAccount.AvailableMicrocredits != 10 {
			t.Fatalf("typed credits projection=%+v", item.CreditAccount)
		}
	}
	// credits 投影失败必须显式返回错误而不是伪装 0。
	failing := New(store, Deps{
		AdminCreditAccount: func(_ *gorm.DB, userID string) (dto.AdminCreditAccount, error) {
			return dto.AdminCreditAccount{}, errors.New("credit account unavailable")
		},
	})
	if _, err := failing.AdminListUsers(dto.Actor{ID: "admin-1", Role: "admin"}, kernel.Query{Page: 1, PageSize: 10}, "", ""); err == nil {
		t.Fatal("expected credit account projection error")
	}
	if _, err := svc.AdminListUsers(dto.Actor{ID: "user-1", Role: "user"}, kernel.Query{}, "", ""); err == nil {
		t.Fatal("expected admin permission error")
	}
	result, err := svc.AdminBulkDisableUsers(dto.Actor{ID: "admin-1", Role: "admin"}, []string{"user-1", "admin-1", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Disabled != 1 || len(revoked) != 1 || revoked[0] != "user-1" || len(cleared) != 1 || cleared[0] != "user-1" {
		t.Fatalf("result=%+v revoked=%v cleared=%v", result, revoked, cleared)
	}
	users, _, _ := repository.NewStore(store).ListUsersFiltered(kernel.Query{Page: 1, PageSize: 10}, "", "")
	for _, u := range users {
		if u.ID == "user-1" && u.Status != dto.UserStatusBan {
			t.Fatalf("user status=%s", u.Status)
		}
	}
	if _, err := svc.AdminBulkDisableUsers(dto.Actor{ID: "admin-1", Role: "admin"}, nil); err == nil {
		t.Fatal("expected empty ids error")
	}
}

func TestAdminBulkDisableUsersCacheFailureIsExplicit(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, Deps{
		RevokeUserSessions: func(_ context.Context, _ *gorm.DB, userID string) error { return nil },
		ClearSessionCache: func(_ context.Context, userID string) error {
			return errors.New("redis unavailable")
		},
	})
	admin := dto.User{ID: "admin-1", Username: "admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive}
	target := dto.User{ID: "user-2", Username: "target-2", Role: dto.UserRoleUser, Status: dto.UserStatusActive}
	if _, err := repository.NewStore(store).SaveUser(admin); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.NewStore(store).SaveUser(target); err != nil {
		t.Fatal(err)
	}
	result, err := svc.AdminBulkDisableUsers(dto.Actor{ID: "admin-1", Role: "admin"}, []string{"user-2"})
	if err == nil {
		t.Fatal("redis cache failure must not report success")
	}
	if result.Disabled != 0 {
		t.Fatalf("failed cache clear should not count success, result=%+v", result)
	}
	user, ok, getErr := repository.NewStore(store).GetUserByID("user-2")
	if getErr != nil || !ok || user.Status != dto.UserStatusBan {
		t.Fatalf("ban must already be committed, user=%+v ok=%v err=%v", user, ok, getErr)
	}
}
