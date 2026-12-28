package repository

import (
	"errors"
	admindto "mfncanvas/internal/modules/admin/dto"
	adminmodel "mfncanvas/internal/modules/admin/model"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxPromptCategoryLevel = 3

// PromptCategoryByCode 根据分类编码查找提示词分类；显式返回数据库错误避免把查询故障误判为不存在。
func (store *Store) PromptCategoryByCode(category string) (admindto.PromptCategory, bool, error) {
	db := store.DB()
	item := adminmodel.PromptCategory{}
	err := db.Where("category = ?", category).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return admindto.PromptCategory{}, false, nil
	}
	if err != nil {
		return admindto.PromptCategory{}, false, err
	}
	return admindto.PromptCategory(item), true, nil
}

// ListPromptCategories 返回数据库中的提示词分类（扁平列表，按层级与排序）。
func (store *Store) ListPromptCategories() ([]admindto.PromptCategory, error) {
	db := store.DB()
	rows := []adminmodel.PromptCategory{}
	// 分类树必须全量读取，禁止固定条数截断导致后代计算/删除不完整。
	if err := db.Order("level asc, sort_order asc, updated_at desc, category asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]admindto.PromptCategory, len(rows))
	for i := range rows {
		items[i] = admindto.PromptCategory(rows[i])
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

// CreatePromptCategory 原子创建提示词分类；依靠主键冲突避免并发重复写入并返回 409。
func (store *Store) CreatePromptCategory(item admindto.PromptCategory) (admindto.PromptCategory, error) {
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
	row := adminmodel.PromptCategory(item)
	res := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "category"}},
		DoNothing: true,
	}).Create(&row)
	if res.Error != nil {
		return item, res.Error
	}
	if res.RowsAffected == 0 {
		return item, kernel.Conflict("分类已存在")
	}
	return admindto.PromptCategory(row), nil
}

// EnsurePromptCategory 确保指定一级分类存在，已存在时静默跳过。
func (store *Store) EnsurePromptCategory(category, name, now string) error {
	category = strings.TrimSpace(category)
	name = strings.TrimSpace(name)
	if category == "" {
		return nil
	}
	if name == "" {
		name = category
	}
	if now == "" {
		now = time.Now().Format(time.RFC3339)
	}
	row := adminmodel.PromptCategory{
		Category:  category,
		Name:      name,
		Level:     1,
		UpdatedAt: now,
	}
	return store.DB().Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "category"}},
		DoNothing: true,
	}).Create(&row).Error
}

// UpsertSyncedPrompt 按稳定 ID 幂等写入外部同步提示词，返回是否为新创建记录。
func (store *Store) UpsertSyncedPrompt(item admindto.Prompt, now string) (bool, error) {
	db := store.DB()
	if now == "" {
		now = time.Now().Format(time.RFC3339)
	}
	existing, exists, err := findPrompt(db, item.ID)
	if err != nil {
		return false, err
	}
	row := adminmodel.Prompt{
		ID:        item.ID,
		Title:     item.Title,
		CoverURL:  item.CoverURL,
		Prompt:    item.Prompt,
		Tags:      item.Tags,
		Category:  item.Category,
		Preview:   item.Preview,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if exists {
		row.CreatedAt = existing.CreatedAt
		return false, db.Save(&row).Error
	}
	return true, db.Create(&row).Error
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
	if err := db.Where("category IN ?", codes).Delete(&adminmodel.Prompt{}).Error; err != nil {
		return err
	}
	return db.Where("category IN ?", codes).Delete(&adminmodel.PromptCategory{}).Error
}

// ListPrompts 按查询条件返回提示词分页列表。
func (store *Store) ListPrompts(q kernel.Query) ([]admindto.Prompt, int64, error) {
	db := store.DB()
	q.Normalize()
	tx, err := store.applyPromptFilters(db.Model(&adminmodel.Prompt{}), q)
	if err != nil {
		return nil, 0, err
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []adminmodel.Prompt
	if err := tx.Order("updated_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	items := make([]admindto.Prompt, len(rows))
	for i := range rows {
		items[i] = admindto.Prompt(rows[i])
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
		query, err := store.applyPromptFilters(db.Model(&adminmodel.Prompt{}), q)
		if err != nil {
			return nil, err
		}
		if lastID != "" {
			query = query.Where("id > ?", lastID)
		}
		var items []adminmodel.Prompt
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
	row := adminmodel.Prompt(item)
	if err := db.Save(&row).Error; err != nil {
		return item, err
	}
	return admindto.Prompt(row), nil
}

// DeletePrompt 删除指定提示词，返回是否命中并实际删除了记录。
func (store *Store) DeletePrompt(id string) (bool, error) {
	db := store.DB()
	res := db.Delete(&adminmodel.Prompt{}, "id = ?", id)
	return res.RowsAffected > 0, res.Error
}

// DeletePrompts 批量删除提示词，返回实际删除的记录数。
func (store *Store) DeletePrompts(ids []string) (int64, error) {
	db := store.DB()
	res := db.Delete(&adminmodel.Prompt{}, "id IN ?", ids)
	return res.RowsAffected, res.Error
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
func findPrompt(db *gorm.DB, id string) (adminmodel.Prompt, bool, error) {
	item := adminmodel.Prompt{}
	err := db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return adminmodel.Prompt{}, false, nil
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
		condition = condition.Or(promptJSONTagsContains(), tag)
	}
	return tx.Where(condition)
}

// promptJSONTagsContains 返回提示词 tags 的 JSON 包含条件（NULLIF 防空串转换 jsonb 报 500）。
func promptJSONTagsContains() string {
	return "jsonb_exists(NULLIF(tags, '')::jsonb, ?)"
}

// isActivePromptOption 判断提示词筛选项有效状态。
func isActivePromptOption(value string) bool {
	return value != "" && value != "全部" && value != "all"
}
