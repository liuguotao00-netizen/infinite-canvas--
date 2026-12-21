package repository

import (
	"errors"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrCanvasEditLease = errors.New("节点正在其他窗口编辑，或编辑权限已过期；本地草稿已保留")

func (store *Store) ListCanvasEditLeases(userID, canvasID string, now time.Time) ([]canvasmodel.CanvasEditLease, error) {
	db := store.DB()
	return ListCanvasEditLeasesTx(db, userID, canvasID, now)
}

func ListCanvasEditLeasesTx(db *gorm.DB, userID, canvasID string, now time.Time) ([]canvasmodel.CanvasEditLease, error) {
	var leases []canvasmodel.CanvasEditLease
	err := db.Where(
		"owner_key = ? AND canvas_id = ? AND expires_at > ?",
		userID, canvasID, now,
	).Limit(2000).Find(&leases).Error
	return leases, err
}

func DeleteCanvasEditLeasesForCanvasTx(db *gorm.DB, userID, canvasID string) error {
	return db.Where("owner_key = ? AND canvas_id = ?", userID, canvasID).Delete(&canvasmodel.CanvasEditLease{}).Error
}

// ChangeCanvasEditLeaseTx 按 owner+canvas+node+field 粒度维护租约。
// 同一节点不同字段由不同 field 行分别持有，互不影响；空 field 表示整节点租约。
// ChangeCanvasEditLease 是 Store 层的字段级租约变更入口。
func (store *Store) ChangeCanvasEditLease(userID, canvasID string, proof canvasmodel.CanvasEditProof, action, newToken string, now time.Time) (*canvasmodel.CanvasEditLease, error) {
	var lease *canvasmodel.CanvasEditLease
	err := store.DB().Transaction(func(tx *gorm.DB) error {
		changed, changeErr := ChangeCanvasEditLeaseTx(tx, userID, canvasID, proof, action, newToken, now)
		if changeErr != nil {
			return changeErr
		}
		lease = changed
		return nil
	})
	return lease, err
}

func ChangeCanvasEditLeaseTx(db *gorm.DB, userID, canvasID string, proof canvasmodel.CanvasEditProof, action, newToken string, now time.Time) (*canvasmodel.CanvasEditLease, error) {
	field := canvasmodel.NormalizeCanvasLeaseField(proof.Field)
	// 先清理该节点已过期租约：租约表以 (owner,canvas,node,field) 为主键，
	// 过期记录仍占用主键，会让后续 acquire 因 UNIQUE 冲突返回 500。
	if err := db.Where(
		"owner_key = ? AND canvas_id = ? AND node_id = ? AND expires_at <= ?",
		userID, canvasID, proof.NodeID, now,
	).Delete(&canvasmodel.CanvasEditLease{}).Error; err != nil {
		return nil, err
	}
	var activeLeases []canvasmodel.CanvasEditLease
	if err := db.Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND expires_at > ?", userID, canvasID, proof.NodeID, now).
		Find(&activeLeases).Error; err != nil {
		return nil, err
	}
	var current *canvasmodel.CanvasEditLease
	for i := range activeLeases {
		if canvasmodel.NormalizeCanvasLeaseField(activeLeases[i].Field) == field {
			current = &activeLeases[i]
			break
		}
	}
	matches := func(lease *canvasmodel.CanvasEditLease) bool {
		return lease != nil && lease.SessionID == proof.SessionID && lease.Token == proof.Token
	}
	if action == "release" {
		if !matches(current) {
			return nil, ErrCanvasEditLease
		}
		return nil, db.Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND field = ?", userID, canvasID, proof.NodeID, field).Delete(&canvasmodel.CanvasEditLease{}).Error
	}
	if action == "renew" && !matches(current) {
		return nil, ErrCanvasEditLease
	}
	if action == "acquire" {
		for i := range activeLeases {
			lease := &activeLeases[i]
			if !canvasmodel.CanvasLeaseFieldsConflict(lease.Field, field) {
				continue
			}
			if canvasmodel.NormalizeCanvasLeaseField(lease.Field) == field && matches(lease) {
				current = lease
				continue
			}
			return nil, ErrCanvasEditLease
		}
	}
	var record canvasmodel.CanvasEditLease
	if current != nil {
		record = *current
		record.Field = field
		record.ExpiresAt = now.Add(30 * time.Second)
		if err := db.Model(&canvasmodel.CanvasEditLease{}).
			Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND field = ?", userID, canvasID, proof.NodeID, field).
			Updates(map[string]any{
				"session_id": record.SessionID,
				"token":      record.Token,
				"expires_at": record.ExpiresAt,
			}).Error; err != nil {
			return nil, err
		}
		return &record, nil
	}
	record = canvasmodel.CanvasEditLease{
		OwnerKey: userID, CanvasID: canvasID, NodeID: proof.NodeID, Field: field,
		SessionID: proof.SessionID, Token: newToken, ExpiresAt: now.Add(30 * time.Second),
	}
	if err := db.Create(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func FinalizeCanvasMutationReceiptTx(db *gorm.DB, receipt canvasmodel.CanvasMutationReceipt) error {
	if receipt.ResultJSON == "" {
		return errors.New("canvas mutation receipt requires a committed result")
	}
	result := db.Model(&canvasmodel.CanvasMutationReceipt{}).Where("id = ? AND payload_digest = ?", receipt.ID, receipt.PayloadDigest).
		Updates(map[string]any{"result_json": receipt.ResultJSON, "revision": receipt.Revision})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("canvas mutation receipt was not finalized")
	}
	return nil
}

func FindCanvasMutationReceiptTx(db *gorm.DB, userID, canvasID, mutationID string) (canvasmodel.CanvasMutationReceipt, bool, error) {
	var receipt canvasmodel.CanvasMutationReceipt
	err := db.Where(
		"owner_key = ? AND canvas_id = ? AND mutation_id = ?",
		userID, canvasID, mutationID,
	).First(&receipt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasMutationReceipt{}, false, nil
	}
	return receipt, err == nil, err
}

func TryCreateCanvasMutationReceiptTx(db *gorm.DB, receipt canvasmodel.CanvasMutationReceipt) (bool, error) {
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_key"}, {Name: "canvas_id"}, {Name: "mutation_id"}},
		DoNothing: true,
	}).Create(&receipt)
	return result.RowsAffected == 1, result.Error
}
