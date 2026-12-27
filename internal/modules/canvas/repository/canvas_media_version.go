package repository

import (
	"errors"
	"strings"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 画布媒体版本仓储：只做版本表与版本号发号器访问，不承载权限/版本树规则。

func (store *Store) GetCanvasMediaVersion(ownerKey, canvasID, versionID string) (*canvasmodel.CanvasMediaVersion, bool, error) {
	var version canvasmodel.CanvasMediaVersion
	err := store.DB().Where("owner_key = ? AND canvas_id = ? AND id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID), strings.TrimSpace(versionID)).First(&version).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &version, true, nil
}

// GetCanvasMediaVersionByID 全局按版本 ID 查询，用于客户端重复 ID 冲突判定（不区分归属，避免泄漏）。
func (store *Store) GetCanvasMediaVersionByID(versionID string) (*canvasmodel.CanvasMediaVersion, bool, error) {
	var version canvasmodel.CanvasMediaVersion
	err := store.DB().Where("id = ?", strings.TrimSpace(versionID)).First(&version).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &version, true, nil
}

func (store *Store) GetCanvasMediaVersionByDedup(ownerKey, canvasID, nodeID, dedupKey string) (*canvasmodel.CanvasMediaVersion, bool, error) {
	var version canvasmodel.CanvasMediaVersion
	err := store.DB().Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND dedup_key = ?",
		strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID), strings.TrimSpace(nodeID), strings.TrimSpace(dedupKey)).First(&version).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &version, true, nil
}

// CanvasMediaVersionNextNumberTx 通过节点发号器分配单调递增版本号：删除最大值后仍不复用。
// 发号器缺省时以当前最大版本号初始化，保证同事务内并发与历史直插行都不会产生重复编号。
func (store *Store) CanvasMediaVersionNextNumberTx(tx *gorm.DB, ownerKey, canvasID, nodeID string) (int, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	nodeID = strings.TrimSpace(nodeID)
	var counter canvasmodel.CanvasMediaVersionCounter
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("owner_key = ? AND canvas_id = ? AND node_id = ?", ownerKey, canvasID, nodeID).
		First(&counter).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var maxNumber int
		if scanErr := tx.Model(&canvasmodel.CanvasMediaVersion{}).
			Where("owner_key = ? AND canvas_id = ? AND node_id = ?", ownerKey, canvasID, nodeID).
			Select("COALESCE(MAX(version_number), 0)").Scan(&maxNumber).Error; scanErr != nil {
			return 0, scanErr
		}
		next := maxNumber + 1
		counter = canvasmodel.CanvasMediaVersionCounter{OwnerKey: ownerKey, CanvasID: canvasID, NodeID: nodeID, LastNumber: next}
		if createErr := tx.Create(&counter).Error; createErr != nil {
			return 0, createErr
		}
		return next, nil
	}
	next := counter.LastNumber + 1
	result := tx.Model(&canvasmodel.CanvasMediaVersionCounter{}).
		Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND last_number = ?", ownerKey, canvasID, nodeID, counter.LastNumber).
		Update("last_number", next)
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected != 1 {
		return 0, errors.New("画布版本号并发更新冲突")
	}
	return next, nil
}

func (store *Store) CreateCanvasMediaVersionTx(tx *gorm.DB, version *canvasmodel.CanvasMediaVersion) error {
	if version == nil {
		return errors.New("缺少画布版本")
	}
	if err := tx.Create(version).Error; err != nil {
		return err
	}
	ids := sharedassets.ExtractResourceIDsFromTexts(
		version.MediaJSON,
		version.CandidatesJSON,
		version.GenerationJSON,
		version.InputSnapshotJSON,
		version.ReceiptJSON,
	)
	if len(ids) == 0 {
		return nil
	}
	createdAt := version.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return database.SyncResourceReferencesTx(
		tx,
		storagedto.ResourceReferenceOwnerCanvasMediaVersion,
		version.ID,
		version.OwnerKey,
		ids,
		createdAt,
	)
}

// GetCanvasMediaVersionAncestorChainTx 使用 PostgreSQL WITH RECURSIVE 单条 SQL 回溯版本祖先链，
// 替代逐跳 N+1 查询，内置路径防环与深度上限保护。
func (store *Store) GetCanvasMediaVersionAncestorChainTx(tx *gorm.DB, ownerKey, canvasID, startVersionID string, maxDepth int) ([]canvasmodel.CanvasMediaVersion, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	startVersionID = strings.TrimSpace(startVersionID)
	if startVersionID == "" {
		return nil, nil
	}
	if maxDepth <= 0 {
		maxDepth = 512
	}
	var rows []canvasmodel.CanvasMediaVersion
	err := tx.Raw(`
WITH RECURSIVE ancestors(id, node_id, parent_version_id, depth, path, cycle) AS (
	SELECT id, node_id, parent_version_id, 1, ARRAY[id]::text[], false
	FROM canvas_media_versions
	WHERE owner_key = ? AND canvas_id = ? AND id = ?
	UNION ALL
	SELECT v.id, v.node_id, v.parent_version_id, a.depth + 1, a.path || v.id::text, (v.id::text = ANY(a.path))
	FROM canvas_media_versions v
	JOIN ancestors a ON v.owner_key = ? AND v.canvas_id = ? AND v.id = a.parent_version_id
	WHERE NOT a.cycle AND a.depth <= ? AND COALESCE(a.parent_version_id, '') <> ''
)
SELECT id, node_id, parent_version_id FROM ancestors ORDER BY depth ASC`,
		ownerKey, canvasID, startVersionID,
		ownerKey, canvasID, maxDepth,
	).Scan(&rows).Error
	return rows, err
}

func (store *Store) CanvasMediaVersionHasChildrenTx(tx *gorm.DB, ownerKey, canvasID, nodeID, versionID string) (bool, error) {
	var count int64
	err := tx.Model(&canvasmodel.CanvasMediaVersion{}).
		Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND parent_version_id = ?",
			strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID), strings.TrimSpace(nodeID), strings.TrimSpace(versionID)).
		Count(&count).Error
	return count > 0, err
}

func (store *Store) DeleteCanvasMediaVersionTx(tx *gorm.DB, ownerKey, canvasID, versionID string) (bool, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	versionID = strings.TrimSpace(versionID)
	result := tx.Where("owner_key = ? AND canvas_id = ? AND id = ?", ownerKey, canvasID, versionID).Delete(&canvasmodel.CanvasMediaVersion{})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 1 {
		if err := database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerCanvasMediaVersion, versionID); err != nil {
			return false, err
		}
	}
	return result.RowsAffected == 1, nil
}

// ListCanvasMediaVersionsForCanvasTx 读取画布全部版本行（含待处理），供 7 天到期回收提取所属资源引用后清理。
func (store *Store) ListCanvasMediaVersionsForCanvasTx(tx *gorm.DB, ownerKey, canvasID string) ([]canvasmodel.CanvasMediaVersion, error) {
	var rows []canvasmodel.CanvasMediaVersion
	err := tx.Where("owner_key = ? AND canvas_id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID)).
		Order("version_number asc, created_at asc, id asc").Find(&rows).Error
	return rows, err
}

// ListCanvasMediaVersionsForAssetGuardTx 一次性预取当前账号存活画布的全部媒体版本行（含主图/候选/快照），
// 供素材反向引用守卫扫描历史版本与候选引用，避免按画布 N+1 查询。
func (store *Store) ListCanvasMediaVersionsForAssetGuardTx(tx *gorm.DB, ownerKey string, canvasIDs []string) ([]canvasmodel.CanvasMediaVersion, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" || len(canvasIDs) == 0 {
		return nil, nil
	}
	var rows []canvasmodel.CanvasMediaVersion
	err := tx.Model(&canvasmodel.CanvasMediaVersion{}).
		Select("id", "canvas_id", "node_id", "media_json", "candidates_json", "generation_json", "input_snapshot_json", "receipt_json").
		Where("owner_key = ? AND canvas_id IN ?", ownerKey, canvasIDs).
		Order("canvas_id asc, id asc").
		Find(&rows).Error
	return rows, err
}

// DeleteCanvasMediaVersionsForCanvasTx 删除画布全部版本行（含待处理）及其结构化资源引用，须与存储回收处于同一外层事务。
func (store *Store) DeleteCanvasMediaVersionsForCanvasTx(tx *gorm.DB, ownerKey, canvasID string) (int64, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	if err := tx.Exec(
		`DELETE FROM resource_references WHERE owner_type = ? AND owner_id IN (SELECT id FROM canvas_media_versions WHERE owner_key = ? AND canvas_id = ?)`,
		storagedto.ResourceReferenceOwnerCanvasMediaVersion, ownerKey, canvasID,
	).Error; err != nil {
		return 0, err
	}
	result := tx.Where("owner_key = ? AND canvas_id = ?", ownerKey, canvasID).
		Delete(&canvasmodel.CanvasMediaVersion{})
	return result.RowsAffected, result.Error
}

// DeleteCanvasMediaVersionCountersForCanvasTx 删除画布全部节点版本号发号器，与版本行同事务清理。
func (store *Store) DeleteCanvasMediaVersionCountersForCanvasTx(tx *gorm.DB, ownerKey, canvasID string) (int64, error) {
	result := tx.Where("owner_key = ? AND canvas_id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID)).
		Delete(&canvasmodel.CanvasMediaVersionCounter{})
	return result.RowsAffected, result.Error
}

func (store *Store) CountCanvasMediaVersionsTx(tx *gorm.DB, ownerKey, canvasID, nodeID string) (int64, error) {
	var count int64
	err := tx.Model(&canvasmodel.CanvasMediaVersion{}).
		Where("owner_key = ? AND canvas_id = ? AND node_id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID), strings.TrimSpace(nodeID)).
		Count(&count).Error
	return count, err
}

// SumCanvasMediaVersionBytesTx 返回账号下全部版本记录（含待处理）的结构化数据字节数。
func (store *Store) SumCanvasMediaVersionBytesTx(tx *gorm.DB, ownerKey string) (int64, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&canvasmodel.CanvasMediaVersion{}).
		Select("COALESCE(SUM(COALESCE(OCTET_LENGTH(media_json),0) + COALESCE(OCTET_LENGTH(candidates_json),0) + COALESCE(OCTET_LENGTH(generation_json),0) + COALESCE(OCTET_LENGTH(input_snapshot_json),0) + COALESCE(OCTET_LENGTH(receipt_json),0)), 0)").
		Where("owner_key = ?", strings.TrimSpace(ownerKey)).Scan(&total).Error
	return total, err
}

// ListCanvasMediaVersionsPage 分页读取节点/画布历史版本（按版本号倒序）。
func (store *Store) ListCanvasMediaVersionsPage(ownerKey, canvasID, nodeID string, offset, limit int) ([]canvasmodel.CanvasMediaVersion, int64, error) {
	build := func() *gorm.DB {
		db := store.DB().Model(&canvasmodel.CanvasMediaVersion{}).
			Where("owner_key = ? AND canvas_id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID))
		if node := strings.TrimSpace(nodeID); node != "" {
			db = db.Where("node_id = ?", node)
		}
		return db
	}
	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []canvasmodel.CanvasMediaVersion
	err := build().Order("version_number desc, created_at desc, id desc").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, total, err
}
