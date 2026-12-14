package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

const MaxPromptCategoryLevel = 3

// PromptCategoryByCode 根据分类编码查找提示词分类。
func PromptCategoryByCode(category string) (model.PromptCategory, bool) {
	db, err := DB()
	if err != nil {
		return model.PromptCategory{}, false
	}
	item := model.PromptCategory{}
	if err := db.Where("category = ?", category).First(&item).Error; err != nil {
		return model.PromptCategory{}, false
	}
	return item, true
}

// ListPromptCategories 返回数据库中的提示词分类（扁平列表，按层级与排序）。
func ListPromptCategories() ([]model.PromptCategory, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	items := []model.PromptCategory{}
	if err := db.Order("level asc, sort_order asc, updated_at desc, category asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListPromptCategoryCodesWithDescendants 返回指定分类及其全部子孙分类编码。
func ListPromptCategoryCodesWithDescendants(category string) ([]string, error) {
	category = strings.TrimSpace(category)
	if category == "" {
		return nil, nil
	}
	items, err := ListPromptCategories()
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
func SavePromptCategory(item model.PromptCategory) (model.PromptCategory, error) {
	db, err := DB()
	if err != nil {
		return item, err
	}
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
func DeletePromptCategoryTree(category string) error {
	codes, err := ListPromptCategoryCodesWithDescendants(category)
	if err != nil {
		return err
	}
	if len(codes) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	if err := db.Where("category IN ?", codes).Delete(&model.Prompt{}).Error; err != nil {
		return err
	}
	return db.Where("category IN ?", codes).Delete(&model.PromptCategory{}).Error
}

// ListPrompts 按查询条件返回提示词分页列表。
func ListPrompts(q model.Query) ([]model.Prompt, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := applyPromptFilters(db.Model(&model.Prompt{}), q)

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []model.Prompt
	if err := tx.Order("updated_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListPromptTags 返回当前提示词查询条件下的全部标签。
func ListPromptTags(q model.Query) ([]string, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	q.Normalize()
	q.Tags = nil
	tx := applyPromptFilters(db.Model(&model.Prompt{}), q)

	var items []model.Prompt
	if err := tx.Select("tags").Find(&items).Error; err != nil {
		return nil, err
	}
	return promptTagsFromItems(items), nil
}

// SavePrompt 保存提示词，并在更新时保留原创建时间。
func SavePrompt(item model.Prompt) (model.Prompt, error) {
	db, err := DB()
	if err != nil {
		return item, err
	}
	if saved, ok, err := findPrompt(db, item.ID); err != nil {
		return item, err
	} else if ok && item.CreatedAt == "" {
		item.CreatedAt = saved.CreatedAt
	}
	item.GithubURL = ""
	return item, db.Save(&item).Error
}

// DeletePrompt 删除指定提示词。
func DeletePrompt(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.Prompt{}, "id = ?", id).Error
}

// DeletePrompts 批量删除提示词。
func DeletePrompts(ids []string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.Prompt{}, "id IN ?", ids).Error
}

// applyPromptFilters 应用提示词列表的搜索条件。
func applyPromptFilters(tx *gorm.DB, q model.Query) *gorm.DB {
	if q.Keyword != "" {
		like := "%" + q.Keyword + "%"
		tx = tx.Where("title LIKE ? OR prompt LIKE ?", like, like)
	}
	if isActivePromptOption(q.Category) {
		codes, err := ListPromptCategoryCodesWithDescendants(q.Category)
		if err == nil && len(codes) > 0 {
			tx = tx.Where("category IN ?", codes)
		} else {
			tx = tx.Where("category = ?", q.Category)
		}
	}
	return applyPromptTagsFilter(tx, q.Tags)
}

// findPrompt 根据 ID 查询提示词。
func findPrompt(db *gorm.DB, id string) (model.Prompt, bool, error) {
	item := model.Prompt{}
	err := db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Prompt{}, false, nil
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

func promptTagsFromItems(items []model.Prompt) []string {
	seen := map[string]bool{}
	tags := []string{}
	for _, item := range items {
		for _, tag := range item.Tags {
			if tag != "" && !seen[tag] {
				seen[tag] = true
				tags = append(tags, tag)
			}
		}
	}
	return tags
}

// promptJSONTagsContains 返回提示词 tags 的 JSON 包含条件。
func promptJSONTagsContains(tx *gorm.DB) string {
	switch tx.Dialector.Name() {
	case "mysql":
		return "JSON_CONTAINS(tags, JSON_QUOTE(?))"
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
