package application

import (
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

func (svc CanvasProjects) admitSaveTx(tx *gorm.DB, userID string, projectID string, nextDataBytes int64, isNew bool) error {
	return svc.WithQuota(userID, func() error {
		// 不再因 tx != nil 跳过只读校验；策略读取失败也必须显式失败，禁止静默回退默认策略。
		if err := svc.RequireWritable(userID); err != nil {
			return err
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
		canvasBytes, err := canvasrepository.NewStore(tx).SumCanvasProjectDataBytesTx(tx, userID)
		if err != nil {
			return err
		}
		assetBytes, err := svc.AssetBytes(tx, userID)
		if err != nil {
			return err
		}
		var oldBytes int64
		if projectID != "" {
			oldBytes, err = canvasrepository.NewStore(tx).CanvasProjectDataBytesTx(tx, projectID, userID)
			if err != nil {
				return err
			}
		}
		delta := nextDataBytes - oldBytes
		if delta < 0 {
			delta = 0
		}
		if canvasBytes+assetBytes+delta > byteLimit {
			return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "结构化数据容量不足")
		}
		return nil
	})
}
