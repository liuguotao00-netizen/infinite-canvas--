package application

import (
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// withQuota 在开启画布数据库事务之前获取账号级存储配额锁：
// 统一锁顺序为 账号存储配额锁（WithQuota）→ 账号级画布锁（LockCanvasOwnerTx）→ 画布/素材行，
// 与建单事务（配额准入在持有出站事务前）保持一致，避免跨模块交叉等待。
func (svc CanvasDocumentService) withQuota(userID string, fn func() error) error {
	if svc.WithQuota == nil {
		return fn()
	}
	return svc.WithQuota(userID, fn)
}

// admitSaveTx 在调用方已经持有配额锁与 owner 锁的事务内校验写准入与结构化数据容量。
func (svc CanvasDocumentService) admitSaveTx(tx *gorm.DB, userID string, projectID string, nextDataBytes int64, isNew bool) error {
	var oldBytes int64
	if !isNew && projectID != "" {
		var err error
		oldBytes, err = canvasrepository.NewStore(tx).CanvasProjectDataBytesTx(tx, projectID, userID)
		if err != nil {
			return err
		}
	}
	return svc.admitSaveWithOldBytesTx(tx, userID, nextDataBytes, oldBytes, isNew)
}

// admitSaveWithOldBytesTx 复用事务内已读取的 oldBytes 校验写准入与结构化数据容量，避免重查 canvas_projects。
func (svc CanvasDocumentService) admitSaveWithOldBytesTx(tx *gorm.DB, userID string, nextDataBytes, oldBytes int64, isNew bool) error {
	// 严格复用当前事务 tx 校验账号只读态，杜绝事务内逃逸外层连接池导致自死锁；策略读取失败显式报错。
	if svc.RequireWritable != nil {
		if err := svc.RequireWritable(tx, userID); err != nil {
			return err
		}
	}
	countLimit, byteLimit, policyErr := svc.Limits(tx)
	if policyErr != nil {
		return policyErr
	}
	if countLimit > 0 && isNew {
		count, err := canvasrepository.NewStore(tx).CountCanvasProjectsTx(tx, userID)
		if err != nil {
			return err
		}
		if count+1 > countLimit {
			return kernel.NewBusinessError(kernel.ReasonCanvasCountExceeded, "画布项目数量已达上限")
		}
	}
	repo := canvasrepository.NewStore(tx)
	canvasBytes, err := repo.SumCanvasProjectDataBytesTx(tx, userID)
	if err != nil {
		return err
	}
	versionBytes, err := repo.SumCanvasMediaVersionBytesTx(tx, userID)
	if err != nil {
		return err
	}
	assetBytes, err := svc.AssetBytes(tx, userID)
	if err != nil {
		return err
	}
	delta := nextDataBytes - oldBytes
	if delta < 0 {
		delta = 0
	}
	if canvasBytes+versionBytes+assetBytes+delta > byteLimit {
		return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "结构化数据容量不足")
	}
	return nil
}
