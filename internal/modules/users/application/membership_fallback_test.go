package application

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestEffectiveUserGroupFallsBackToBaseGroupAfterMembershipExpires(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	endsAt := now.Add(30 * 24 * time.Hour).Format(time.RFC3339)
	user := usersdto.User{ID: "u-group-fallback", UserGroup: "basic"}

	active := true
	resolver := func(_ *gorm.DB, _ string, _ time.Time) (string, string, bool, error) {
		if !active {
			return "", "", false, nil
		}
		return "vip", endsAt, true, nil
	}
	code, gotEnd, err := EffectiveUserGroupCodeWith(nil, user, now, resolver)
	if err != nil || code != "vip" || gotEnd != endsAt {
		t.Fatalf("active membership group = (%q,%q,%v), want (vip,%q,nil)", code, gotEnd, err, endsAt)
	}

	active = false
	code, gotEnd, err = EffectiveUserGroupCodeWith(nil, user, now.Add(31*24*time.Hour), resolver)
	if err != nil || code != "basic" || gotEnd != "" {
		t.Fatalf("expired membership must fall back to base group basic without stale end, got (%q,%q,%v)", code, gotEnd, err)
	}
}

func TestEffectiveUserGroupFailsClosedWhenMembershipReadFails(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	user := usersdto.User{ID: "u-group-failure", UserGroup: "basic"}
	readErr := errors.New("payment orders unavailable")
	resolver := func(_ *gorm.DB, _ string, _ time.Time) (string, string, bool, error) {
		return "", "", false, readErr
	}
	code, endsAt, err := EffectiveUserGroupCodeWith(nil, user, now, resolver)
	if !errors.Is(err, readErr) || code != "" || endsAt != "" {
		t.Fatalf("membership read failure must not fall back to base group, got (%q,%q,%v)", code, endsAt, err)
	}
}
