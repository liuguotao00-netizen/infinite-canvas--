package repository

import (
	"errors"
	"strings"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrCanvasEditLease = errors.New("节点正在其他窗口编辑，或编辑权限已过期；本地草稿已保留")

func (store *Store) ListCanvasEditLeases(userID, canvasID string, now time.Time) ([]canvasmodel.CanvasEditLease, error) {
	db := store.DB()
	return ListCanvasEditLeasesTx(db, userID, canvasID, now)
}

func ListCanvasEditLeasesTx(db *gorm.DB, userID, canvasID string, now time.Time) ([]canvasmodel.CanvasEditLease, error) {
	leases := []canvasmodel.CanvasEditLease{}
	err := db.Where(
		"owner_key = ? AND canvas_id = ? AND expires_at > ?",
		userID, canvasID, now,
	).Limit(2000).Find(&leases).Error
	return leases, err
}

func DeleteCanvasEditLeasesForCanvasTx(db *gorm.DB, userID, canvasID string) error {
	return db.Where("owner_key = ? AND canvas_id = ?", userID, canvasID).Delete(&canvasmodel.CanvasEditLease{}).Error
}

// DeleteCanvasMutationReceiptsForCanvasTx 在物理删除画布的同一事务内清理该画布的全部变更回执。
func DeleteCanvasMutationReceiptsForCanvasTx(db *gorm.DB, userID, canvasID string) error {
	return db.Where("owner_key = ? AND canvas_id = ?", strings.TrimSpace(userID), strings.TrimSpace(canvasID)).
		Delete(&canvasmodel.CanvasMutationReceipt{}).Error
}

// DeleteExpiredCanvasMutationReceipts 分批删除创建时间早于 cutoff 的过期画布变更回执，
// 避免 canvas_mutation_receipts 表无限增长且单次删除受 limit 限制防长事务锁表。
func (store *Store) DeleteExpiredCanvasMutationReceipts(cutoff time.Time, limit int) (int64, error) {
	if limit <= 0 {
		limit = 1000
	}
	db := store.DB()
	var ids []string
	if err := db.Model(&canvasmodel.CanvasMutationReceipt{}).
		Where("created_at < ?", cutoff).
		Order("created_at ASC, id ASC").
		Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res := db.Where("id IN ?", ids).Delete(&canvasmodel.CanvasMutationReceipt{})
	return res.RowsAffected, res.Error
}

// ChangeCanvasEditLeaseTx 按 owner+canvas+node 唯一维度维护节点级编辑租约。
// 节点唯一主键保证同一节点只有一条记录；过期记录在获取新租约时替换。
// 第二个返回值表示是否需要广播（仅 acquire 新建/接管或 release 改变可见所有权时为 true；
// renew 与同一持有者续期不改变其他窗口可见的所有权事实，不广播）。
func (store *Store) ChangeCanvasEditLease(userID, canvasID string, proof canvasmodel.CanvasEditProof, action, newToken string, now time.Time) (*canvasmodel.CanvasEditLease, error) {
	var lease *canvasmodel.CanvasEditLease
	err := store.DB().Transaction(func(tx *gorm.DB) error {
		changed, _, changeErr := ChangeCanvasEditLeaseTx(tx, userID, canvasID, proof, action, newToken, now)
		if changeErr != nil {
			return changeErr
		}
		lease = changed
		return nil
	})
	return lease, err
}

func ChangeCanvasEditLeaseTx(db *gorm.DB, userID, canvasID string, proof canvasmodel.CanvasEditProof, action, newToken string, now time.Time) (*canvasmodel.CanvasEditLease, bool, error) {
	nodeID := strings.TrimSpace(proof.NodeID)
	proof.NodeID = nodeID
	proof.SessionID = strings.TrimSpace(proof.SessionID)
	proof.Token = strings.TrimSpace(proof.Token)

	var current canvasmodel.CanvasEditLease
	err := db.Where("owner_key = ? AND canvas_id = ? AND node_id = ?", userID, canvasID, nodeID).First(&current).Error
	exists := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}
	active := exists && canvasmodel.CanvasLeaseActive(current, now)
	matches := active && canvasmodel.CanvasLeaseCredentialMatches(current, proof)

	switch action {
	case "release":
		if !matches {
			return nil, false, ErrCanvasEditLease
		}
		result := db.Where(
			"owner_key = ? AND canvas_id = ? AND node_id = ? AND session_id = ? AND token = ? AND expires_at > ?",
			userID, canvasID, nodeID, proof.SessionID, proof.Token, now,
		).Delete(&canvasmodel.CanvasEditLease{})
		if result.Error != nil {
			return nil, false, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, false, ErrCanvasEditLease
		}
		return nil, true, nil
	case "renew":
		if !matches {
			return nil, false, ErrCanvasEditLease
		}
		expiresAt := now.Add(canvasmodel.CanvasEditLeaseTTL)
		result := db.Model(&canvasmodel.CanvasEditLease{}).Where(
			"owner_key = ? AND canvas_id = ? AND node_id = ? AND session_id = ? AND token = ? AND expires_at > ?",
			userID, canvasID, nodeID, proof.SessionID, proof.Token, now,
		).Updates(map[string]any{"expires_at": expiresAt})
		if result.Error != nil {
			return nil, false, result.Error
		}
		if result.RowsAffected != 1 {
			return nil, false, ErrCanvasEditLease
		}
		current.ExpiresAt = expiresAt
		return &current, false, nil
	case "acquire":
		if active {
			if !matches {
				return nil, false, ErrCanvasEditLease
			}
			expiresAt := now.Add(canvasmodel.CanvasEditLeaseTTL)
			result := db.Model(&canvasmodel.CanvasEditLease{}).Where(
				"owner_key = ? AND canvas_id = ? AND node_id = ? AND session_id = ? AND token = ? AND expires_at > ?",
				userID, canvasID, nodeID, proof.SessionID, proof.Token, now,
			).Updates(map[string]any{"expires_at": expiresAt})
			if result.Error != nil {
				return nil, false, result.Error
			}
			if result.RowsAffected != 1 {
				return nil, false, ErrCanvasEditLease
			}
			current.ExpiresAt = expiresAt
			return &current, false, nil
		}
		if exists {
			if err := db.Where(
				"owner_key = ? AND canvas_id = ? AND node_id = ? AND expires_at <= ?",
				userID, canvasID, nodeID, now,
			).Delete(&canvasmodel.CanvasEditLease{}).Error; err != nil {
				return nil, false, err
			}
		}
		record := canvasmodel.CanvasEditLease{
			OwnerKey: userID, CanvasID: canvasID, NodeID: nodeID,
			SessionID: proof.SessionID, Token: newToken, ExpiresAt: now.Add(canvasmodel.CanvasEditLeaseTTL),
		}
		if err := db.Create(&record).Error; err != nil {
			if isUniqueConstraintError(err) {
				return nil, false, ErrCanvasEditLease
			}
			return nil, false, err
		}
		return &record, true, nil
	default:
		return nil, false, ErrCanvasEditLease
	}
}

// ListCanvasProjectsForAssetGuardTx 预取该账号未删除画布供素材反向引用检查，固定按 id 升序加行锁。
func ListCanvasProjectsForAssetGuardTx(tx *gorm.DB, ownerKey string) ([]canvasmodel.CanvasProject, error) {
	projects := make([]canvasmodel.CanvasProject, 0)
	err := tx.Model(&canvasmodel.CanvasProject{}).
		Select("id", "project_data").
		Where("owner_key = ?", strings.TrimSpace(ownerKey)).
		Order("id ASC").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Find(&projects).Error
	return projects, err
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
