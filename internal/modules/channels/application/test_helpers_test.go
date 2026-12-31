package application

import (
	"testing"

	"gorm.io/gorm"
)

func mustNewTestService(t *testing.T, store *gorm.DB, deps Deps) Service {
	t.Helper()
	svc, err := New(store, deps)
	if err != nil {
		t.Fatalf("channels/application.New failed: %v", err)
	}
	return svc
}
