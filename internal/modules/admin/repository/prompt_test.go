package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	adminmodel "mfncanvas/internal/modules/admin/model"
	"mfncanvas/internal/platform/kernel"
)

// TestPromptCategoriesAndTagsHaveNoHardLimit 验证分类树/标签聚合不再受 500/5000 固定截断影响，
// 分类后代计算覆盖全量分类，标签扫描覆盖全部提示词。
func TestPromptCategoriesAndTagsHaveNoHardLimit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	db := store
	root := adminmodel.PromptCategory{Category: "root", Name: "根", Level: 1, UpdatedAt: time.Now().Format(time.RFC3339)}
	categories := make([]adminmodel.PromptCategory, 0, 600)
	categories = append(categories, root)
	for i := 0; i < 599; i++ {
		categories = append(categories, adminmodel.PromptCategory{
			Category: "root-child-" + itoaRepo(i), Name: "子分类", ParentID: "root", Level: 2,
			UpdatedAt: time.Now().Format(time.RFC3339),
		})
	}
	if err := db.CreateInBatches(categories, 100).Error; err != nil {
		t.Fatalf("insert categories: %v", err)
	}
	repo := NewStore(store)
	all, err := repo.ListPromptCategories()
	if err != nil || len(all) != 600 {
		t.Fatalf("categories len=%d err=%v", len(all), err)
	}
	codes, err := repo.ListPromptCategoryCodesWithDescendants("root")
	if err != nil || len(codes) != 600 {
		t.Fatalf("descendant codes len=%d err=%v", len(codes), err)
	}
	for i := 0; i < 5001; i++ {
		item := adminmodel.Prompt{
			ID: "prompt-bulk-" + itoaRepo(i), Title: "p", Prompt: "p", Category: "root-child-0",
			Tags: []string{"tag-" + itoaRepo(i)}, CreatedAt: time.Now().Format(time.RFC3339), UpdatedAt: time.Now().Format(time.RFC3339),
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("insert prompt %d: %v", i, err)
		}
	}
	tags, err := repo.ListPromptTags(kernel.Query{Category: "root"})
	if err != nil {
		t.Fatalf("list tags: %v", err)
	}
	if len(tags) != 5001 {
		t.Fatalf("tags len=%d want 5001", len(tags))
	}
	// 删除分类树必须包含全部分类后代。
	if err := repo.DeletePromptCategoryTree("root"); err != nil {
		t.Fatalf("delete tree: %v", err)
	}
	remaining, err := repo.ListPromptCategories()
	if err != nil || len(remaining) != 0 {
		t.Fatalf("remaining categories=%d err=%v", len(remaining), err)
	}
}

func itoaRepo(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
