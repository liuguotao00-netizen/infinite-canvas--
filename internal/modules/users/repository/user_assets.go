package repository

import (
	"context"
	"encoding/json"
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) AssetsPage(userID string, page, pageSize int, filter usersdto.AssetPageFilter) ([]usersdto.Asset, int64, error) {
	db := store.DB()
	var err error
	query := assetFilteredQuery(db.Model(&usersmodel.Asset{}).Where("user_id = ?", userID), filter, true)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []usersmodel.Asset
	err = query.Order("updated_at desc, id desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	items := make([]usersdto.Asset, len(rows))
	for i := range rows {
		items[i] = usersdto.Asset(rows[i])
	}
	return items, total, err
}

func (store *Store) AssetFacets(userID string, status string) ([]usersdto.AssetFacetRow, []usersdto.AssetFacetRow, []usersdto.AssetFacetRow, error) {
	db := store.DB()
	base := func() *gorm.DB {
		return assetFilteredQuery(db.Model(&usersmodel.Asset{}).Where("user_id = ?", userID), usersdto.AssetPageFilter{Status: status}, false)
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
	var rows []usersmodel.Asset
	// 单用户素材同步列表设硬上限，避免无限增长素材表拖垮内存。
	if err := db.Model(&usersmodel.Asset{}).Where("user_id = ?", userID).Select("id, updated_at").Order("updated_at desc, id desc").Limit(5000).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]usersdto.AssetRevision, 0, len(rows))
	for _, row := range rows {
		items = append(items, usersdto.AssetRevision{ID: row.ID, UpdatedAt: row.UpdatedAt})
	}
	return items, nil
}

var ErrAssetNotFound = errors.New("素材不存在")

// FindAssetsByPrimaryResourceToken 按账号与主资源检索令牌预筛素材候选；
// 调用方必须逐条使用同一规范身份精确比较（SQL LIKE 只做保守预筛，避免首页模糊分页漏命中）。
func (store *Store) FindAssetsByPrimaryResourceToken(userID, token, excludeID string) ([]usersdto.Asset, error) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return nil, nil
	}
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(token)
	query := store.DB().Where("user_id = ? AND kind <> ? AND payload LIKE ? ESCAPE '\\'", userID, "text", "%"+escaped+"%")
	if excludeID = strings.TrimSpace(excludeID); excludeID != "" {
		query = query.Where("id <> ?", excludeID)
	}
	var rows []usersmodel.Asset
	err := query.Order("updated_at asc, id asc").Limit(200).Find(&rows).Error
	items := make([]usersdto.Asset, len(rows))
	for i := range rows {
		items[i] = usersdto.Asset(rows[i])
	}
	return items, err
}

// FindAssetsByResourceKeys 在单次 SQL 查询中按精确资源键 IN 匹配当前用户的非文本素材候选；
// 调用方必须再按规范主资源键精确过滤，确保带不同签名参数的 URL 也能准确命中。
func (store *Store) FindAssetsByResourceKeys(ctx context.Context, userID string, exactKeys, _ []string) ([]usersdto.Asset, error) {
	userID = strings.TrimSpace(userID)
	exactKeys = uniqueTrimmedValues(exactKeys...)
	if userID == "" || len(exactKeys) == 0 {
		return nil, nil
	}
	var rows []usersmodel.Asset
	err := store.WithContext(ctx).DB().
		Where("user_id = ? AND kind <> ?", userID, "text").
		Where(
			"(left(ltrim(payload), 1) = '{' AND (COALESCE(payload::jsonb -> 'data' ->> 'storageKey', '') IN ? OR COALESCE(payload::jsonb -> 'metadata' ->> 'resourceKey', '') IN ? OR COALESCE(payload::jsonb -> 'data' ->> 'dataUrl', '') IN ? OR COALESCE(payload::jsonb -> 'data' ->> 'url', '') IN ?))",
			exactKeys, exactKeys, exactKeys, exactKeys,
		).
		Order("updated_at desc, id desc").
		Limit(1000).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]usersdto.Asset, len(rows))
	for i := range rows {
		items[i] = usersdto.Asset(rows[i])
	}
	return items, nil
}

func (store *Store) AssetsForUserIDsTx(tx *gorm.DB, userID string, ids []string) ([]usersdto.Asset, error) {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil, nil
	}
	if tx == nil {
		db := store.DB()
		tx = db
	}
	var rows []usersmodel.Asset
	// ID 集合由调用方显式传入（最多 200 个），查询范围有界。
	// ids 由上层批量接口限制条数；仍显式限制上限，避免异常入参扩大扫描。
	err := tx.Where("user_id = ? AND id IN ?", userID, ids).Limit(500).Find(&rows).Error
	items := make([]usersdto.Asset, len(rows))
	for i := range rows {
		items[i] = usersdto.Asset(rows[i])
	}
	return items, err
}

func (store *Store) GetAsset(userID, id string) (*usersdto.Asset, error) {
	db := store.DB()
	var row usersmodel.Asset
	if err := db.Where("id = ? AND user_id = ?", id, userID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}
	item := usersdto.Asset(row)
	return &item, nil
}

// lockRowsForUpdate 在事务内附加行级 FOR UPDATE 锁。
func lockRowsForUpdate(query *gorm.DB) *gorm.DB {
	return query.Clauses(clause.Locking{Strength: "UPDATE"})
}

// GetAssetForUpdateTx 在事务内读取并锁定素材行（存在则锁），用于反向引用校验与写入串行。
func (store *Store) GetAssetForUpdateTx(tx *gorm.DB, userID, id string) (*usersdto.Asset, error) {
	if tx == nil {
		tx = store.DB()
	}
	var row usersmodel.Asset
	query := lockRowsForUpdate(tx.Where("id = ? AND user_id = ?", id, userID))
	if err := query.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAssetNotFound
		}
		return nil, err
	}
	item := usersdto.Asset(row)
	return &item, nil
}

// AssetsForUserIDsForUpdateTx 按固定 id 顺序读取并锁定一批素材行。
func (store *Store) AssetsForUserIDsForUpdateTx(tx *gorm.DB, userID string, ids []string) ([]usersdto.Asset, error) {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil, nil
	}
	if tx == nil {
		tx = store.DB()
	}
	var rows []usersmodel.Asset
	query := lockRowsForUpdate(tx.Where("user_id = ? AND id IN ?", userID, ids).Order("id ASC").Limit(1000))
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]usersdto.Asset, len(rows))
	for i := range rows {
		items[i] = usersdto.Asset(rows[i])
	}
	return items, nil
}

func (store *Store) SaveAssetRow(item *usersdto.Asset) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		return NewStore(tx).SaveAssetRowTx(tx, item)
	})
}

func (store *Store) SaveAssetRowTx(tx *gorm.DB, item *usersdto.Asset) error {
	if tx == nil {
		tx = store.DB()
	}
	row := usersmodel.Asset(*item)
	if err := tx.Save(&row).Error; err != nil {
		return err
	}
	ids := sharedassets.ExtractResourceIDsFromTexts(row.Payload, row.CoverURL)
	return database.SyncResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerAsset, row.ID, row.UserID, ids, time.Now().UTC())
}

func (store *Store) DeleteAssetsTx(tx *gorm.DB, userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if tx == nil {
		tx = store.DB()
	}
	var ownedIDs []string
	if err := tx.Model(&usersmodel.Asset{}).Where("user_id = ? AND id IN ?", userID, ids).Pluck("id", &ownedIDs).Error; err != nil {
		return err
	}
	if len(ownedIDs) == 0 {
		return nil
	}
	if err := tx.Where("user_id = ? AND id IN ?", userID, ownedIDs).Delete(&usersmodel.Asset{}).Error; err != nil {
		return err
	}
	return database.DeleteResourceReferencesByOwnersTx(tx, storagedto.ResourceReferenceOwnerAsset, ownedIDs)
}

func (store *Store) CountAssets(userID string) (int64, error) {
	db := store.DB()
	var err error
	var count int64
	err = db.Model(&usersmodel.Asset{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func (store *Store) queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx == nil {
		return nil, errors.New("数据库连接未初始化")
	}
	return tx, nil
}

func (store *Store) SumAssetPayloadBytes(userID string) (int64, error) {
	return store.SumAssetPayloadBytesTx(store.DB(), userID)
}

func (store *Store) SumAssetPayloadBytesTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&usersmodel.Asset{}).Select("COALESCE(SUM(OCTET_LENGTH(COALESCE(payload, ''))), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

// FindExpiredArchivedAssetsPage 按 (updated_at, id) 稳定游标分页读取超过保留期的归档素材。
// 游标只向前推进，即使前面的条目持续被画布引用也不会挡住后续可清理条目。
func (store *Store) FindExpiredArchivedAssetsPage(cutoff, afterUpdatedAt, afterID string, limit int) ([]usersdto.Asset, error) {
	db := store.DB()
	if limit <= 0 {
		limit = 100
	}
	query := db.Where("status = ? AND updated_at <= ?", usersdto.AssetStatusArchived, cutoff)
	if afterUpdatedAt != "" {
		query = query.Where("(updated_at > ? OR (updated_at = ? AND id > ?))", afterUpdatedAt, afterUpdatedAt, afterID)
	}
	var rows []usersmodel.Asset
	err := query.Order("updated_at asc, id asc").Limit(limit).Find(&rows).Error
	items := make([]usersdto.Asset, len(rows))
	for i := range rows {
		items[i] = usersdto.Asset(rows[i])
	}
	return items, err
}

func (store *Store) AssetFolders(userID string) ([]usersdto.AssetFolder, error) {
	db := store.DB()
	var err error
	var rows []usersmodel.AssetFolder
	// 单用户素材文件夹数量为界内集合，仍设置 1000 条上限防止异常增长。
	err = db.Where("user_id = ?", userID).Order("position asc, created_at asc").Limit(1000).Find(&rows).Error
	folders := make([]usersdto.AssetFolder, len(rows))
	for i := range rows {
		folders[i] = usersdto.AssetFolder(rows[i])
	}
	return folders, err
}

func (store *Store) AssetFolderForUser(userID, folderID string) (*usersdto.AssetFolder, error) {
	db := store.DB()
	var row usersmodel.AssetFolder
	if err := db.Where("id = ? AND user_id = ?", folderID, userID).First(&row).Error; err != nil {
		return nil, err
	}
	folder := usersdto.AssetFolder(row)
	return &folder, nil
}

func (store *Store) AssetFolderNameExists(userID, nameKey, excludeID string) (bool, error) {
	db := store.DB()
	var err error
	q := db.Model(&usersmodel.AssetFolder{}).Where("user_id = ? AND name_key = ?", userID, nameKey)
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
	err = db.Model(&usersmodel.AssetFolder{}).Select("COALESCE(MAX(position), -1) AS maximum").Where("user_id = ?", userID).Scan(&row).Error
	return row.Maximum + 1, err
}

func (store *Store) CreateAssetFolder(folder *usersdto.AssetFolder) error {
	db := store.DB()
	row := usersmodel.AssetFolder(*folder)
	return db.Create(&row).Error
}

func (store *Store) UpdateAssetFolder(folder *usersdto.AssetFolder) error {
	db := store.DB()
	result := db.Model(&usersmodel.AssetFolder{}).Where("id = ? AND user_id = ?", folder.ID, folder.UserID).Updates(map[string]any{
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
		var folder usersmodel.AssetFolder
		if err := tx.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
			return err
		}
		var assets []usersmodel.Asset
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
		result := tx.Delete(&usersmodel.AssetFolder{}, "id = ? AND user_id = ?", folderID, userID)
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
	var assets []usersmodel.Asset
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
		if err := tx.Model(&usersmodel.Asset{}).Where("id = ? AND user_id = ?", assets[i].ID, userID).Updates(map[string]any{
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
