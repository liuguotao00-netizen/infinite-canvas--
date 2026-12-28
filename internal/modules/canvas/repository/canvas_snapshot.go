package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"

	"gorm.io/gorm"
)

// ShouldThrottleCanvasSnapshotTx 检查距离最近一次历史快照是否仍在节流窗口内，
// 供上层在节流期内零反序列化直接跳过快照构造。
func ShouldThrottleCanvasSnapshotTx(
	ctx context.Context,
	tx *gorm.DB,
	ownerKey, canvasID string,
	now time.Time,
	minInterval time.Duration,
) (bool, error) {
	if tx == nil || minInterval <= 0 {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var latest struct {
		CreatedAt time.Time
	}
	err := tx.WithContext(ctx).Model(&canvasmodel.CanvasSnapshot{}).
		Select("created_at").
		Where("owner_key = ? AND canvas_id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID)).
		Order("created_at DESC, id DESC").
		Limit(1).
		Take(&latest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return now.Sub(latest.CreatedAt) < minInterval, nil
}

// MaybeCreateCanvasSnapshotTx 在调用方事务内按节流间隔写入整画布快照，并同事务裁剪超出 maxKeep 的旧快照。
// 当 force 为 true（如 before_restore / before_resource_repair）时跳过时间节流强制写入。
// 调用方必须已持有账号级画布锁（LockCanvasOwnerTx）与画布行锁（LockCanvasMutation）。
func MaybeCreateCanvasSnapshotTx(
	ctx context.Context,
	tx *gorm.DB,
	snapshot canvasmodel.CanvasSnapshot,
	minInterval time.Duration,
	maxKeep int,
	force bool,
) (bool, error) {
	if tx == nil {
		return false, errors.New("canvas snapshot requires transaction")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	db := tx.WithContext(ctx)
	snapshot.OwnerKey = strings.TrimSpace(snapshot.OwnerKey)
	snapshot.CanvasID = strings.TrimSpace(snapshot.CanvasID)
	snapshot.ID = strings.TrimSpace(snapshot.ID)
	if snapshot.OwnerKey == "" || snapshot.CanvasID == "" || snapshot.ID == "" {
		return false, errors.New("canvas snapshot identity is required")
	}
	if snapshot.CreatedAt.IsZero() {
		snapshot.CreatedAt = time.Now().UTC()
	}

	if !force && minInterval > 0 {
		var latest struct {
			CreatedAt time.Time
		}
		err := db.Model(&canvasmodel.CanvasSnapshot{}).
			Select("created_at").
			Where("owner_key = ? AND canvas_id = ?", snapshot.OwnerKey, snapshot.CanvasID).
			Order("created_at DESC, id DESC").
			Limit(1).
			Take(&latest).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
		if err == nil && snapshot.CreatedAt.Sub(latest.CreatedAt) < minInterval {
			return false, nil
		}
	}

	if err := db.Create(&snapshot).Error; err != nil {
		return false, err
	}

	if maxKeep > 0 {
		var staleIDs []string
		if err := db.Model(&canvasmodel.CanvasSnapshot{}).
			Where("owner_key = ? AND canvas_id = ?", snapshot.OwnerKey, snapshot.CanvasID).
			Order("created_at DESC, id DESC").
			Offset(maxKeep).
			Pluck("id", &staleIDs).Error; err != nil {
			return false, err
		}
		if len(staleIDs) > 0 {
			if err := db.Where("owner_key = ? AND canvas_id = ? AND id IN ?", snapshot.OwnerKey, snapshot.CanvasID, staleIDs).
				Delete(&canvasmodel.CanvasSnapshot{}).Error; err != nil {
				return false, err
			}
		}
	}

	return true, nil
}

// ListCanvasSnapshots 按创建时间倒序查询画布历史快照摘要（显式排除 payload_json 大字段）。
func (store *Store) ListCanvasSnapshots(ctx context.Context, ownerKey, canvasID string, limit int) ([]canvasmodel.CanvasSnapshot, error) {
	if limit <= 0 {
		limit = 20
	}
	db := store.WithContext(ctx).DB()
	snapshots := make([]canvasmodel.CanvasSnapshot, 0)
	err := db.Model(&canvasmodel.CanvasSnapshot{}).
		Select("id", "owner_key", "canvas_id", "revision", "reason", "title", "node_count", "storage_bytes", "created_at").
		Where("owner_key = ? AND canvas_id = ?", strings.TrimSpace(ownerKey), strings.TrimSpace(canvasID)).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&snapshots).Error
	return snapshots, err
}

// GetCanvasSnapshot 查询单条整画布历史快照完整记录（含 payload_json）。
func (store *Store) GetCanvasSnapshot(ctx context.Context, ownerKey, canvasID, snapshotID string) (canvasmodel.CanvasSnapshot, bool, error) {
	return GetCanvasSnapshotTx(ctx, store.WithContext(ctx).DB(), ownerKey, canvasID, snapshotID)
}

// GetCanvasSnapshotTx 在事务内查询单条整画布历史快照完整记录。
func GetCanvasSnapshotTx(ctx context.Context, tx *gorm.DB, ownerKey, canvasID, snapshotID string) (canvasmodel.CanvasSnapshot, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var snapshot canvasmodel.CanvasSnapshot
	err := tx.WithContext(ctx).
		Where("owner_key = ? AND canvas_id = ? AND id = ?",
			strings.TrimSpace(ownerKey),
			strings.TrimSpace(canvasID),
			strings.TrimSpace(snapshotID),
		).
		First(&snapshot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasSnapshot{}, false, nil
	}
	return snapshot, err == nil, err
}

// DeleteCanvasSnapshotsByCanvasIDsTx 在物理硬删画布的同一事务内级联清理对应历史快照，杜绝孤儿数据。
func DeleteCanvasSnapshotsByCanvasIDsTx(ctx context.Context, tx *gorm.DB, ownerKey string, canvasIDs []string) error {
	if tx == nil || len(canvasIDs) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return tx.WithContext(ctx).
		Where("owner_key = ? AND canvas_id IN ?", strings.TrimSpace(ownerKey), canvasIDs).
		Delete(&canvasmodel.CanvasSnapshot{}).Error
}
