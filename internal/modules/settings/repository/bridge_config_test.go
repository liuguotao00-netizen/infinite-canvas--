package repository

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

func TestEditBridgeConfigEditsSystemPrivateSettingInTx(t *testing.T) {
	db := testdb.OpenTestDB(t)

	// 无 private 行时幂等无错。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return EditBridgeConfig(tx, "bridge-1", func(raw []byte, bridgeID string) (json.RawMessage, bool, error) {
			return raw, false, nil
		})
	}); err != nil {
		t.Fatalf("empty setting should succeed: %v", err)
	}

	if err := db.Exec(
		"INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, ?, ?)",
		string(settingsdto.SettingKeyPrivate),
		`{"channels":[{"id":"c1","bridgeId":"bridge-1"}]}`,
		"2026-01-01T00:00:00Z",
		"2026-01-01T00:00:00Z",
	).Error; err != nil {
		t.Fatal(err)
	}

	calledID := ""
	if err := db.Transaction(func(tx *gorm.DB) error {
		return EditBridgeConfig(tx, "bridge-1", func(raw []byte, bridgeID string) (json.RawMessage, bool, error) {
			calledID = bridgeID
			return json.RawMessage(`{"channels":[{"id":"c1"}]}`), true, nil
		})
	}); err != nil {
		t.Fatalf("EditBridgeConfig failed: %v", err)
	}
	if calledID != "bridge-1" {
		t.Fatalf("calledID=%q want bridge-1", calledID)
	}

	var value string
	if err := db.Raw("SELECT value FROM settings WHERE key = ?", string(settingsdto.SettingKeyPrivate)).Scan(&value).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(value, "bridge-1") {
		t.Fatalf("bridge reference should be cleared, got: %s", value)
	}
}
