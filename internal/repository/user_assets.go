package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func AssetsPage(userID string, page, pageSize int, filter model.AssetPageFilter) ([]model.Asset, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query := assetFilteredQuery(db.Model(&model.Asset{}).Where("user_id = ?", userID), filter, true)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.Asset
	err = query.Order("updated_at desc, id desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	return items, total, err
}

func AssetFacets(userID string, status string) ([]model.AssetFacetRow, []model.AssetFacetRow, []model.AssetFacetRow, error) {
	db, err := DB()
	if err != nil {
		return nil, nil, nil, err
	}
	base := func() *gorm.DB {
		return assetFilteredQuery(db.Model(&model.Asset{}).Where("user_id = ?", userID), model.AssetPageFilter{Status: status}, false)
	}
	var kindRows, categoryRows, folderRows []model.AssetFacetRow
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

func ListAssetRevisions(userID string) ([]model.AssetRevision, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var rows []model.Asset
	if err := db.Model(&model.Asset{}).Where("user_id = ?", userID).Select("id, updated_at").Order("updated_at desc, id desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]model.AssetRevision, 0, len(rows))
	for _, row := range rows {
		items = append(items, model.AssetRevision{ID: row.ID, UpdatedAt: row.UpdatedAt})
	}
	return items, nil
}

var ErrAssetNotFound = errors.New("素材不存在")

func AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	return AssetsForUserIDsTx(nil, userID, ids)
}

func AssetsForUserIDsTx(tx *gorm.DB, userID string, ids []string) ([]model.Asset, error) {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil, nil
	}
	if tx == nil {
		db, err := DB()
		if err != nil {
			return nil, err
		}
		tx = db
	}
	var items []model.Asset
	err := tx.Where("user_id = ? AND id IN ?", userID, ids).Find(&items).Error
	return items, err
}

func GetAsset(userID, id string) (*model.Asset, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.Asset
	if err := db.Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}
	return &item, nil
}

func SaveAssetRow(item *model.Asset) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(item).Error
}

func DeleteAssets(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("user_id = ? AND id IN ?", userID, ids).Delete(&model.Asset{}).Error
}

func CountAssets(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.Asset{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx != nil {
		return tx, nil
	}
	return DB()
}

func SumAssetPayloadBytes(userID string) (int64, error) {
	return SumAssetPayloadBytesTx(nil, userID)
}

func SumAssetPayloadBytesTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := queryDB(tx)
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.Asset{}).Select("COALESCE(SUM(LENGTH(payload)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func SumCanvasProjectDataBytes(userID string) (int64, error) {
	return SumCanvasProjectDataBytesTx(nil, userID)
}

func SumCanvasProjectDataBytesTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := queryDB(tx)
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.CanvasProject{}).Select("COALESCE(SUM(LENGTH(project_data)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func CountCanvasProjects(userID string) (int64, error) {
	return CountCanvasProjectsTx(nil, userID)
}

func CountCanvasProjectsTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := queryDB(tx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.CanvasProject{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func FindExpiredArchivedAssets(cutoff string, limit int) ([]model.Asset, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	var items []model.Asset
	err = db.Where("status = ? AND updated_at <= ?", model.AssetStatusArchived, cutoff).
		Order("updated_at asc, id asc").Limit(limit).Find(&items).Error
	return items, err
}

func AssetFolders(userID string) ([]model.AssetFolder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var folders []model.AssetFolder
	err = db.Where("user_id = ?", userID).Order("position asc, created_at asc").Find(&folders).Error
	return folders, err
}

func AssetFolderForUser(userID, folderID string) (*model.AssetFolder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var folder model.AssetFolder
	if err := db.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
		return nil, err
	}
	return &folder, nil
}

func AssetFolderNameExists(userID, nameKey, excludeID string) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	q := db.Model(&model.AssetFolder{}).Where("user_id = ? AND name_key = ?", userID, nameKey)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	err = q.Count(&count).Error
	return count > 0, err
}

func NextAssetFolderPosition(userID string) (int, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var row struct{ Maximum int }
	err = db.Model(&model.AssetFolder{}).Select("COALESCE(MAX(position), -1) AS maximum").Where("user_id = ?", userID).Scan(&row).Error
	return row.Maximum + 1, err
}

func CreateAssetFolder(folder *model.AssetFolder) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(folder).Error
}

func UpdateAssetFolder(folder *model.AssetFolder) error {
	db, err := DB()
	if err != nil {
		return err
	}
	result := db.Model(&model.AssetFolder{}).Where("id = ? AND user_id = ?", folder.ID, folder.UserID).Updates(map[string]any{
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

func DeleteAssetFolder(userID, folderID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var folder model.AssetFolder
		if err := tx.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
			return err
		}
		var assets []model.Asset
		if err := tx.Where("user_id = ? AND folder_id = ?", userID, folderID).Find(&assets).Error; err != nil {
			return err
		}
		ids := make([]string, len(assets))
		for i := range assets {
			ids[i] = assets[i].ID
		}
		if err := moveAssetsToFolder(tx, userID, ids, ""); err != nil {
			return err
		}
		result := tx.Delete(&model.AssetFolder{}, "id = ? AND user_id = ?", folderID, userID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func MoveAssetsToFolder(userID string, assetIDs []string, folderID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return moveAssetsToFolder(tx, userID, assetIDs, folderID)
	})
}

func assetFilteredQuery(query *gorm.DB, filter model.AssetPageFilter, includeSearch bool) *gorm.DB {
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
		query = query.Where("COALESCE(status, '') <> ?", model.AssetStatusArchived)
	case "archived":
		query = query.Where("status = ?", model.AssetStatusArchived)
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
	var assets []model.Asset
	if err := tx.Where("user_id = ? AND id IN ?", userID, assetIDs).Find(&assets).Error; err != nil {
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
		if err := tx.Model(&model.Asset{}).Where("id = ? AND user_id = ?", assets[i].ID, userID).Updates(map[string]any{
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
