package repository

import (
	"errors"
	admindto "mfncanvas/internal/modules/admin/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"gorm.io/gorm"
)

const MaxPromptCategoryLevel = 3

// PromptCategoryByCode 根据分类编码查找提示词分类。
func (store *Store) PromptCategoryByCode(category string) (admindto.PromptCategory, bool) {
	db := store.DB()
	item := admindto.PromptCategory{}
	if err := db.Where("category = ?", category).First(&item).Error; err != nil {
		return admindto.PromptCategory{}, false
	}
	return item, true
}

// ListPromptCategories 返回数据库中的提示词分类（扁平列表，按层级与排序）。
func (store *Store) ListPromptCategories() ([]admindto.PromptCategory, error) {
	db := store.DB()
	items := []admindto.PromptCategory{}
	// 分类树必须全量读取，禁止固定条数截断导致后代计算/删除不完整。
	if err := db.Order("level asc, sort_order asc, updated_at desc, category asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListPromptCategoryCodesWithDescendants 返回指定分类及其全部子孙分类编码。
func (store *Store) ListPromptCategoryCodesWithDescendants(category string) ([]string, error) {
	category = strings.TrimSpace(category)
	if category == "" {
		return nil, nil
	}
	items, err := store.ListPromptCategories()
	if err != nil {
		return nil, err
	}
	children := map[string][]string{}
	for _, item := range items {
		if item.ParentID == "" {
			continue
		}
		children[item.ParentID] = append(children[item.ParentID], item.Category)
	}
	result := []string{category}
	queue := []string{category}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, child := range children[current] {
			result = append(result, child)
			queue = append(queue, child)
		}
	}
	return result, nil
}

// SavePromptCategory 创建或更新提示词分类。
func (store *Store) SavePromptCategory(item admindto.PromptCategory) (admindto.PromptCategory, error) {
	db := store.DB()
	item.Category = strings.TrimSpace(item.Category)
	item.Name = strings.TrimSpace(item.Name)
	item.ParentID = strings.TrimSpace(item.ParentID)
	if item.Category == "" || item.Name == "" {
		return item, errors.New("分类编码和名称不能为空")
	}
	if item.Level < 1 {
		item.Level = 1
	}
	if item.UpdatedAt == "" {
		item.UpdatedAt = time.Now().Format(time.RFC3339)
	}
	return item, db.Save(&item).Error
}

// DeletePromptCategoryTree 删除分类及其全部子孙分类。
func (store *Store) DeletePromptCategoryTree(category string) error {
	codes, err := store.ListPromptCategoryCodesWithDescendants(category)
	if err != nil {
		return err
	}
	if len(codes) == 0 {
		return nil
	}
	db := store.DB()
	if err := db.Where("category IN ?", codes).Delete(&admindto.Prompt{}).Error; err != nil {
		return err
	}
	return db.Where("category IN ?", codes).Delete(&admindto.PromptCategory{}).Error
}

// ListPrompts 按查询条件返回提示词分页列表。
func (store *Store) ListPrompts(q kernel.Query) ([]admindto.Prompt, int64, error) {
	db := store.DB()
	q.Normalize()
	tx, err := store.applyPromptFilters(db.Model(&admindto.Prompt{}), q)
	if err != nil {
		return nil, 0, err
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []admindto.Prompt
	if err := tx.Order("updated_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListPromptTags 返回当前提示词查询条件下的全部标签（按主键分批扫描，不受固定条数截断）。
func (store *Store) ListPromptTags(q kernel.Query) ([]string, error) {
	db := store.DB()
	q.Normalize()
	q.Tags = nil
	tags := []string{}
	seen := map[string]bool{}
	lastID := ""
	const batchSize = 1000
	for {
		query, err := store.applyPromptFilters(db.Model(&admindto.Prompt{}), q)
		if err != nil {
			return nil, err
		}
		if lastID != "" {
			query = query.Where("id > ?", lastID)
		}
		var items []admindto.Prompt
		if err := query.Select("id", "tags").Order("id asc").Limit(batchSize).Find(&items).Error; err != nil {
			return nil, err
		}
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			lastID = item.ID
			for _, tag := range item.Tags {
				if tag != "" && !seen[tag] {
					seen[tag] = true
					tags = append(tags, tag)
				}
			}
		}
		if len(items) < batchSize {
			break
		}
	}
	return tags, nil
}

// SavePrompt 保存提示词，并在更新时保留原创建时间。
func (store *Store) SavePrompt(item admindto.Prompt) (admindto.Prompt, error) {
	db := store.DB()
	if saved, ok, err := findPrompt(db, item.ID); err != nil {
		return item, err
	} else if ok && item.CreatedAt == "" {
		item.CreatedAt = saved.CreatedAt
	}
	item.GithubURL = ""
	return item, db.Save(&item).Error
}

// DeletePrompt 删除指定提示词。
func (store *Store) DeletePrompt(id string) error {
	db := store.DB()
	return db.Delete(&admindto.Prompt{}, "id = ?", id).Error
}

// DeletePrompts 批量删除提示词。
func (store *Store) DeletePrompts(ids []string) error {
	db := store.DB()
	return db.Delete(&admindto.Prompt{}, "id IN ?", ids).Error
}

// applyPromptFilters 应用提示词列表的搜索条件。
func (store *Store) applyPromptFilters(tx *gorm.DB, q kernel.Query) (*gorm.DB, error) {
	if q.Keyword != "" {
		like := "%" + q.Keyword + "%"
		tx = tx.Where("title LIKE ? OR prompt LIKE ?", like, like)
	}
	if isActivePromptOption(q.Category) {
		codes, err := store.ListPromptCategoryCodesWithDescendants(q.Category)
		if err != nil {
			return nil, err
		}
		if len(codes) > 0 {
			tx = tx.Where("category IN ?", codes)
		} else {
			tx = tx.Where("category = ?", q.Category)
		}
	}
	return applyPromptTagsFilter(tx, q.Tags), nil
}

// findPrompt 根据 ID 查询提示词。
func findPrompt(db *gorm.DB, id string) (admindto.Prompt, bool, error) {
	item := admindto.Prompt{}
	err := db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return admindto.Prompt{}, false, nil
	}
	return item, err == nil, err
}

// applyPromptTagsFilter 应用 JSON 标签条件。
func applyPromptTagsFilter(tx *gorm.DB, tags []string) *gorm.DB {
	if len(tags) == 0 {
		return tx
	}
	condition := tx.Session(&gorm.Session{NewDB: true})
	for _, tag := range tags {
		condition = condition.Or(promptJSONTagsContains(tx), tag)
	}
	return tx.Where(condition)
}

// promptJSONTagsContains 返回提示词 tags 的 JSON 包含条件。
func promptJSONTagsContains(tx *gorm.DB) string {
	switch tx.Dialector.Name() {
	case "postgres":
		return "jsonb_exists(tags::jsonb, ?)"
	default:
		return "EXISTS (SELECT 1 FROM json_each(tags) WHERE value = ?)"
	}
}

// isActivePromptOption 判断提示词筛选项有效状态。
func isActivePromptOption(value string) bool {
	return value != "" && value != "全部" && value != "all"
}
