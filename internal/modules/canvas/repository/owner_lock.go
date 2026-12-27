package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/shared/workspace"
)

// LockCanvasOwnerTx 获取账号级画布写锁，统一所有画布引用/素材引用竞争的锁顺序：
// 使用事务级咨询锁（按 ownerKey 稳定 hash）；调用顺序固定为 owner → 素材行 → 画布行（或 owner → 画布行 → 读取素材）。
func LockCanvasOwnerTx(tx *gorm.DB, ownerKey string) error {
	if tx == nil {
		return errors.New("缺失画布事务")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return errors.New("画布归属键无效")
	}
	return database.AdvisoryXactLockKey(tx, workspace.CanvasOwnerAdvisoryLockKey(ownerKey))
}
