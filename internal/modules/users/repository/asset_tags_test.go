package repository

import (
	"testing"
	"time"

	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

// TestListAssetsEmptyTagsStringDoesNot500OnPostgres 验证 M-B6：
// 当 official_assets.tags 为空串 "" 时，NULLIF(tags, ”)::jsonb 不会在 PostgreSQL 触发 invalid input syntax for type json 500。
func TestListAssetsEmptyTagsStringDoesNot500OnPostgres(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.Exec(
		`INSERT INTO official_assets (id, title, category, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"asset-empty-tags", "empty", "cat", "", now, now,
	).Error; err != nil {
		t.Fatalf("insert empty tags asset: %v", err)
	}
	if err := db.Exec(
		`INSERT INTO official_assets (id, title, category, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"asset-cyber-tags", "cyber", "cat", `["cyber","neon"]`, now, now,
	).Error; err != nil {
		t.Fatalf("insert json tags asset: %v", err)
	}

	items, total, err := NewStore(db).ListAssets(kernel.Query{Tags: []string{"cyber"}, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAssets with empty tags row must not fail: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "asset-cyber-tags" {
		t.Fatalf("unexpected items=%+v total=%d", items, total)
	}
}
