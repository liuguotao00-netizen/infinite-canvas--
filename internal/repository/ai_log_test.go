package repository

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
)

func TestAICallLogSaveListIsDatabaseOnly(t *testing.T) {
	logDir := t.TempDir()
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:", AILogDir: logDir}
	db, err := DB()
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "log-user", Username: "ada", Role: model.UserRoleUser, Status: model.UserStatusActive, CreatedAt: time.Now().Format(time.RFC3339)}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	item := model.AICallLog{
		ID: "log-1", UserID: user.ID, UserDisplayName: "ignored-on-write",
		Endpoint: "/api/v1/images", Method: "POST", Model: "demo", RequestKind: model.AICallRequestKindCreate, Status: model.AICallStatusFailed, StatusCode: 500, Failed: true,
		Error: "boom", CreatedAt: time.Now().Format(time.RFC3339),
	}
	if err := SaveAICallLog(item); err != nil {
		t.Fatal(err)
	}
	items, total, err := ListAICallLogs(model.Query{Keyword: "boom", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != item.ID || !items[0].Failed || items[0].UserDisplayName != user.Username {
		t.Fatalf("list = %+v total=%d", items, total)
	}
	removed, err := DeleteAICallLogsBefore(time.Now().Add(time.Minute).Format(time.RFC3339))
	if err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	matches, err := filepath.Glob(filepath.Join(logDir, "ai-calls-*.log"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("log files written: %v", matches)
	}
	if _, err := os.Stat(logDir); err != nil {
		t.Fatal(err)
	}
}
