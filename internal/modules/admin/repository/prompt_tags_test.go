package repository

import (
	"testing"
	"time"

	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

// TestListPromptsEmptyTagsStringDoesNot500OnPostgres 验证 M-B6：
// 当 prompts.tags 为空串 "" 时，NULLIF(tags, ”)::jsonb 不会在 PostgreSQL 触发 500 错误。
func TestListPromptsEmptyTagsStringDoesNot500OnPostgres(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.Exec(
		`INSERT INTO prompts (id, title, prompt, category, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"prompt-empty-tags", "empty", "body", "cat", "", now, now,
	).Error; err != nil {
		t.Fatalf("insert empty tags prompt: %v", err)
	}
	if err := db.Exec(
		`INSERT INTO prompts (id, title, prompt, category, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"prompt-cyber-tags", "cyber", "body", "cat", `["cyber"]`, now, now,
	).Error; err != nil {
		t.Fatalf("insert json tags prompt: %v", err)
	}

	items, total, err := NewStore(db).ListPrompts(kernel.Query{Tags: []string{"cyber"}, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListPrompts with empty tags row must not fail: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "prompt-cyber-tags" {
		t.Fatalf("unexpected items=%+v total=%d", items, total)
	}
}
