package service

import (
	"time"

	"gorm.io/gorm"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/repository"
)

func deleteCanvasProjectsClearingLeases(ownerKey string, ids []string, deletedAt string) error {
	db, err := repository.DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return db.Transaction(func(tx *gorm.DB) error {
		for _, canvasID := range ids {
			leases, err := repository.ListCanvasEditLeasesTx(tx, ownerKey, canvasID, now)
			if err != nil {
				return err
			}
			if len(leases) > 0 {
				return conflictReason(kernel.ReasonCanvasEditLeaseConflict, "画布仍有节点正在编辑，请稍后再删除")
			}
			if err := repository.DeleteCanvasEditLeasesForCanvasTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if err := repository.DeleteCanvasShareTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
		}
		return repository.SoftDeleteUserCanvasProjectsTx(tx, ownerKey, ids, deletedAt)
	})
}
