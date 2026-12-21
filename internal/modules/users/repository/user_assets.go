package repository

import (
	"encoding/json"
	"errors"
	usersdto "mfncanvas/internal/modules/users/dto"
	"strings"
	"time"

	"gorm.io/gorm"
)

func (store *Store) AssetsPage(userID string, page, pageSize int, filter usersdto.AssetPageFilter) ([]usersdto.Asset, int64, error) {
	db := store.DB()
	var err error
	query := assetFilteredQuery(db.Model(&usersdto.Asset{}).Where("user_id = ?", userID), filter, true)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []usersdto.Asset
	err = query.Order("updated_at desc, id desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	return items, total, err
}

func (store *Store) AssetFacets(userID string, status string) ([]usersdto.AssetFacetRow, []usersdto.AssetFacetRow, []usersdto.AssetFacetRow, error) {
	db := store.DB()
	base := func() *gorm.DB {
		return assetFilteredQuery(db.Model(&usersdto.Asset{}).Where("user_id = ?", userID), usersdto.AssetPageFilter{Status: status}, false)
	}
	var kindRows, categoryRows, folderRows []usersdto.AssetFacetRow
	if err := base().Select("kind AS key, COUNT(*) AS count").Group("kind").Scan(&kindRows).Error; err != nil {
		return nil, nil, nil, err
	}
	if err := base().Select("category AS key, COUNT(*) AS count").Group("category").Scan(&categoryRows).Error; err != nil {
		return nil, nil, nil, err
	}
	if err := base().Select("folder_id AS key, COUNT(*) AS count").Group("folder_id").Scan(&folderRows).Error; err != nil {
		return nil, nil, nil, err
	}
	return kindRows, categoryRows, folderRows, nil
}

func (store *Store) ListAssetRevisions(userID string) ([]usersdto.AssetRevision, error) {
	db := store.DB()
	var rows []usersdto.Asset
	// 单用户素材同步列表设硬上限，避免无限增长素材表拖垮内存。
	if err := db.Model(&usersdto.Asset{}).Where("user_id = ?", userID).Select("id, updated_at").Order("updated_at desc, id desc").Limit(5000).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]usersdto.AssetRevision, 0, len(rows))
	for _, row := range rows {
		items = append(items, usersdto.AssetRevision{ID: row.ID, UpdatedAt: row.UpdatedAt})
	}
	return items, nil
}

var ErrAssetNotFound = errors.New("素材不存在")

func (store *Store) AssetsForUserIDsTx(tx *gorm.DB, userID string, ids []string) ([]usersdto.Asset, error) {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil, nil
	}
	if tx == nil {
		db := store.DB()
		tx = db
	}
	var items []usersdto.Asset
	// ID 集合由调用方显式传入（最多 200 个），查询范围有界。
	// ids 由上层批量接口限制条数；仍显式限制上限，避免异常入参扩大扫描。
	err := tx.Where("user_id = ? AND id IN ?", userID, ids).Limit(500).Find(&items).Error
	return items, err
}

func (store *Store) GetAsset(userID, id string) (*usersdto.Asset, error) {
	db := store.DB()
	var item usersdto.Asset
	if err := db.Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}
	return &item, nil
}

func (store *Store) SaveAssetRow(item *usersdto.Asset) error {
	db := store.DB()
	return db.Save(item).Error
}

func (store *Store) DeleteAssets(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	db := store.DB()
	return db.Where("user_id = ? AND id IN ?", userID, ids).Delete(&usersdto.Asset{}).Error
}

func (store *Store) CountAssets(userID string) (int64, error) {
	db := store.DB()
	var err error
	var count int64
	err = db.Model(&usersdto.Asset{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func (store *Store) queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx != nil {
		return tx, nil
	}
	return store.DB(), nil
}

func (store *Store) SumAssetPayloadBytes(userID string) (int64, error) {
	return store.SumAssetPayloadBytesTx(nil, userID)
}

func (store *Store) SumAssetPayloadBytesTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&usersdto.Asset{}).Select("COALESCE(SUM(LENGTH(payload)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func (store *Store) FindExpiredArchivedAssets(cutoff string, limit int) ([]usersdto.Asset, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 100
	}
	var items []usersdto.Asset
	err = db.Where("status = ? AND updated_at <= ?", usersdto.AssetStatusArchived, cutoff).
		Order("updated_at asc, id asc").Limit(limit).Find(&items).Error
	return items, err
}

func (store *Store) AssetFolders(userID string) ([]usersdto.AssetFolder, error) {
	db := store.DB()
	var err error
	var folders []usersdto.AssetFolder
	// 单用户素材文件夹数量为界内集合，仍设置 1000 条上限防止异常增长。
	err = db.Where("user_id = ?", userID).Order("position asc, created_at asc").Limit(1000).Find(&folders).Error
	return folders, err
}

func (store *Store) AssetFolderForUser(userID, folderID string) (*usersdto.AssetFolder, error) {
	db := store.DB()
	var folder usersdto.AssetFolder
	if err := db.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
		return nil, err
	}
	return &folder, nil
}

func (store *Store) AssetFolderNameExists(userID, nameKey, excludeID string) (bool, error) {
	db := store.DB()
	var err error
	q := db.Model(&usersdto.AssetFolder{}).Where("user_id = ? AND name_key = ?", userID, nameKey)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	err = q.Count(&count).Error
	return count > 0, err
}

func (store *Store) NextAssetFolderPosition(userID string) (int, error) {
	db := store.DB()
	var err error
	var row struct{ Maximum int }
	err = db.Model(&usersdto.AssetFolder{}).Select("COALESCE(MAX(position), -1) AS maximum").Where("user_id = ?", userID).Scan(&row).Error
	return row.Maximum + 1, err
}

func (store *Store) CreateAssetFolder(folder *usersdto.AssetFolder) error {
	db := store.DB()
	return db.Create(folder).Error
}

func (store *Store) UpdateAssetFolder(folder *usersdto.AssetFolder) error {
	db := store.DB()
	result := db.Model(&usersdto.AssetFolder{}).Where("id = ? AND user_id = ?", folder.ID, folder.UserID).Updates(map[string]any{
		"name": folder.Name, "name_key": folder.NameKey, "updated_at": folder.UpdatedAt,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (store *Store) DeleteAssetFolder(userID, folderID string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		var folder usersdto.AssetFolder
		if err := tx.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
			return err
		}
		var assets []usersdto.Asset
		if err := tx.Where("user_id = ? AND folder_id = ?", userID, folderID).Limit(2000).Find(&assets).Error; err != nil {
			return err
		}
		ids := make([]string, len(assets))
		for i := range assets {
			ids[i] = assets[i].ID
		}
		if err := moveAssetsToFolder(tx, userID, ids, ""); err != nil {
			return err
		}
		result := tx.Delete(&usersdto.AssetFolder{}, "id = ? AND user_id = ?", folderID, userID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (store *Store) MoveAssetsToFolder(userID string, assetIDs []string, folderID string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		return moveAssetsToFolder(tx, userID, assetIDs, folderID)
	})
}

func assetFilteredQuery(query *gorm.DB, filter usersdto.AssetPageFilter, includeSearch bool) *gorm.DB {
	if value := strings.TrimSpace(filter.Kind); value != "" {
		query = query.Where("kind = ?", value)
	}
	if value := strings.TrimSpace(filter.Category); value != "" {
		query = query.Where("category = ?", value)
	}
	if filter.Uncategorized {
		query = query.Where("folder_id = '' OR folder_id IS NULL")
	} else if filter.FolderID != nil {
		query = query.Where("folder_id = ?", strings.TrimSpace(*filter.FolderID))
	}
	switch strings.TrimSpace(filter.Status) {
	case "active":
		query = query.Where("COALESCE(status, '') <> ?", usersdto.AssetStatusArchived)
	case "archived":
		query = query.Where("status = ?", usersdto.AssetStatusArchived)
	case "":
	default:
		query = query.Where("status = ?", strings.TrimSpace(filter.Status))
	}
	if includeSearch {
		if value := strings.ToLower(strings.TrimSpace(filter.Query)); value != "" {
			pattern := "%" + value + "%"
			query = query.Where("LOWER(title) LIKE ? OR LOWER(payload) LIKE ?", pattern, pattern)
		}
	}
	return query
}

func moveAssetsToFolder(tx *gorm.DB, userID string, assetIDs []string, folderID string) error {
	if len(assetIDs) == 0 {
		return nil
	}
	var assets []usersdto.Asset
	// assetIDs 由批量操作接口限制上限。
	// 批量移动/分组接口传入 ID 集合，带上限避免一次扫描整表。
	if err := tx.Where("user_id = ? AND id IN ?", userID, assetIDs).Limit(1000).Find(&assets).Error; err != nil {
		return err
	}
	if len(assets) != len(assetIDs) {
		return gorm.ErrRecordNotFound
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i := range assets {
		payloadJSON, err := assetPayloadWithFolder(assets[i].Payload, folderID, now)
		if err != nil {
			return err
		}
		if err := tx.Model(&usersdto.Asset{}).Where("id = ? AND user_id = ?", assets[i].ID, userID).Updates(map[string]any{
			"folder_id": folderID, "payload": payloadJSON, "updated_at": now,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

func assetPayloadWithFolder(payloadJSON, folderID, updatedAt string) (string, error) {
	var payload map[string]any
	if strings.TrimSpace(payloadJSON) == "" {
		payload = map[string]any{}
	} else if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return "", err
	}
	if folderID == "" {
		delete(payload, "folderId")
	} else {
		payload["folderId"] = folderID
	}
	payload["updatedAt"] = updatedAt
	encoded, err := json.Marshal(payload)
	return string(encoded), err
}

func uniqueTrimmedValues(values ...string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			result = append(result, value)
			seen[value] = true
		}
	}
	return result
}
