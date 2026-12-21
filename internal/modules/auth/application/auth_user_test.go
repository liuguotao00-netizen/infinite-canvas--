package application

import (
	"errors"
	"testing"

	userssvc "mfncanvas/internal/modules/users/service"

	"gorm.io/gorm"
)

func TestBuildAuthUserCreditsComesFromCreditAccountProjection(t *testing.T) {
	svc := New(nil, Deps{
		Credits: func(_ *gorm.DB, userID string) (float64, error) {
			if userID != "u1" {
				t.Fatalf("userID=%q", userID)
			}
			return 12.5, nil
		},
		UserGroup: func(*gorm.DB, string) (PublicUserGroup, error) {
			return PublicUserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 9000}, nil
		},
	})
	user, err := svc.buildAuthUser(nil, userssvc.AuthAccount{ID: "u1", Username: "alice", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if user.Credits != 12.5 || user.UserGroup.Code != "vip" {
		t.Fatalf("user=%+v", user)
	}
	// credits 投影失败必须显式返回错误，不得回退为 0 或读取 users 持久字段。
	failing := New(nil, Deps{Credits: func(*gorm.DB, string) (float64, error) { return 0, errors.New("credit account unavailable") }})
	if _, err := failing.buildAuthUser(nil, userssvc.AuthAccount{ID: "u1", Username: "alice", Role: "user"}); err == nil {
		t.Fatal("expected credits projection error")
	}
	missing := New(nil, Deps{})
	if _, err := missing.buildAuthUser(nil, userssvc.AuthAccount{ID: "u1", Username: "alice", Role: "user"}); err == nil {
		t.Fatal("expected missing credits projection error")
	}
}
