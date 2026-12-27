package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
	sharedassets "mfncanvas/internal/shared/assets"
	"time"

	"gorm.io/gorm"
)

// ListAssets 按查询条件返回公开素材分页列表。
func (store *Store) ListAssets(q kernel.Query) ([]usersdto.OfficialAsset, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := applyAssetFilters(db.Model(&usersmodel.OfficialAsset{}), q)

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []usersmodel.OfficialAsset
	err = tx.Order("updated_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	items := make([]usersdto.OfficialAsset, len(rows))
	for i := range rows {
		items[i] = usersdto.OfficialAsset(rows[i])
	}
	return items, total, err
}

// ListAssetFilters 返回当前公开素材查询条件下的全部标签和分类。
func (store *Store) ListAssetFilters(q kernel.Query) ([]string, []string, error) {
	db := store.DB()
	q.Normalize()
	q.Tags = nil
	q.Category = ""
	tx := applyAssetFilters(db.Model(&usersmodel.OfficialAsset{}), q)

	var items []usersmodel.OfficialAsset
	// 公开素材库为运营配置集合，仍加硬上限防止异常膨胀。
	if err := tx.Select("tags", "category").Limit(5000).Find(&items).Error; err != nil {
		return nil, nil, err
	}
	categories := []string{}
	seen := map[string]bool{}
	for _, item := range items {
		if item.Category != "" && !seen[item.Category] {
			seen[item.Category] = true
			categories = append(categories, item.Category)
		}
	}
	return assetTagsFromItems(items), categories, nil
}

// SaveAsset 在同一事务内保存公开素材并同步维护 resource_references（official_asset），
// 更新时保留原创建时间。
func (store *Store) SaveAsset(item usersdto.OfficialAsset) (usersdto.OfficialAsset, error) {
	db := store.DB()
	var savedRow usersmodel.OfficialAsset
	err := db.Transaction(func(tx *gorm.DB) error {
		if saved, ok, err := findOfficialAsset(tx, item.ID); err != nil {
			return err
		} else if ok && item.CreatedAt == "" {
			item.CreatedAt = saved.CreatedAt
		}
		row := usersmodel.OfficialAsset(item)
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		resourceIDs := sharedassets.ExtractResourceIDsFromTexts(row.CoverURL, row.Content, row.URL)
		if err := database.SyncResourceReferencesTx(
			tx,
			storagedto.ResourceReferenceOwnerOfficialAsset,
			row.ID,
			"",
			resourceIDs,
			time.Now().UTC(),
		); err != nil {
			return err
		}
		savedRow = row
		return nil
	})
	if err != nil {
		return item, err
	}
	return usersdto.OfficialAsset(savedRow), nil
}

// DeleteAsset 在同一事务内删除指定公开素材并清理其 resource_references（official_asset）引用。
func (store *Store) DeleteAsset(id string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerOfficialAsset, id); err != nil {
			return err
		}
		return tx.Delete(&usersmodel.OfficialAsset{}, "id = ?", id).Error
	})
}

func applyAssetFilters(tx *gorm.DB, q kernel.Query) *gorm.DB {
	if q.Keyword != "" {
		like := "%" + q.Keyword + "%"
		tagsColumn := "CAST(tags AS TEXT)"
		tx = tx.Where("title LIKE ? OR description LIKE ? OR content LIKE ? OR category LIKE ? OR "+tagsColumn+" LIKE ?", like, like, like, like, like)
	}
	if isActiveAssetOption(q.Type) {
		tx = tx.Where("type = ?", q.Type)
	}
	if isActiveAssetOption(q.Category) {
		tx = tx.Where("category = ?", q.Category)
	}
	return applyAssetTagsFilter(tx, q.Tags)
}

func findOfficialAsset(db *gorm.DB, id string) (usersmodel.OfficialAsset, bool, error) {
	item := usersmodel.OfficialAsset{}
	err := db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.OfficialAsset{}, false, nil
	}
	return item, err == nil, err
}

func applyAssetTagsFilter(tx *gorm.DB, tags []string) *gorm.DB {
	if len(tags) == 0 {
		return tx
	}
	condition := tx.Session(&gorm.Session{NewDB: true})
	for _, tag := range tags {
		condition = condition.Or(assetJSONTagsContains(), tag)
	}
	return tx.Where(condition)
}

func assetTagsFromItems(items []usersmodel.OfficialAsset) []string {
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

func assetJSONTagsContains() string {
	return "jsonb_exists(NULLIF(tags, '')::jsonb, ?)"
}

func isActiveAssetOption(value string) bool {
	return value != "" && value != "全部" && value != "all"
}
