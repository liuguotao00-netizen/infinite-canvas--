package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/platform/database"
)

func TestStorageUsageQueryFailureIsExplicit(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "u-usage", Role: "user"}}
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{},
		Users:    users,
		Profile:  fakeStorageProfile{},
		UsageQuery: func(db *gorm.DB, userID string) (StructuredUsage, error) {
			return StructuredUsage{}, errors.New("usage unavailable")
		},
	})
	if _, err := svc.CurrentUserStorageUsage(context.Background()); err == nil {
		t.Fatal("usage query failure must propagate")
	}
	if _, err := svc.BuildUserStorageMetrics("u-usage", nil, time.Now()); err == nil {
		t.Fatal("admin metrics must propagate usage query failure")
	}
}
