package service

import (
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"

	"time"

	"gorm.io/gorm"
)

func DeleteCanvasProjectsClearingLeases(store *gorm.DB, ownerKey string, ids []string, deletedAt string) error {
	db := store
	now := time.Now().UTC()
	return db.Transaction(func(tx *gorm.DB) error {
		for _, canvasID := range ids {
			leases, err := canvasrepo.ListCanvasEditLeasesTx(tx, ownerKey, canvasID, now)
			if err != nil {
				return err
			}
			if len(leases) > 0 {
				return ConflictReason(kernel.ReasonCanvasEditLeaseConflict, "画布仍有节点正在编辑，请稍后再删除")
			}
			if err := canvasrepo.DeleteCanvasEditLeasesForCanvasTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if err := canvasrepo.DeleteCanvasShareTx(tx, ownerKey, canvasID); err != nil {
				return err
			}
		}
		return canvasrepo.SoftDeleteUserCanvasProjectsTx(tx, ownerKey, ids, deletedAt)
	})
}
