package database

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	resourceRefMaxResourceIDLen = 64
	resourceRefMaxOwnerTypeLen  = 32
	resourceRefMaxOwnerIDLen    = 80
	resourceRefMaxUserIDLen     = 64
	resourceRefInsertBatchSize  = 200
)

type resourceReferenceRow struct {
	ID         string    `gorm:"column:id"`
	ResourceID string    `gorm:"column:resource_id"`
	OwnerType  string    `gorm:"column:owner_type"`
	OwnerID    string    `gorm:"column:owner_id"`
	UserID     string    `gorm:"column:user_id"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

// SyncResourceReferencesTx 在调用方事务 tx 内按差集幂等同步单个引用方 (ownerType, ownerID) 的结构化资源引用：
//   - 引用集合未变化时零写入，避免高频画布/任务保存产生死元组写放大；
//   - 仅删除失效引用并以 ON CONFLICT DO NOTHING 写入新增引用，杜绝并发 23505 污染事务；
//   - tx 为 nil 时返回错误，严禁静默跳过或逃逸连接池。
func SyncResourceReferencesTx(tx *gorm.DB, ownerType, ownerID, userID string, resourceIDs []string, now time.Time) error {
	if tx == nil {
		return errors.New("同步资源引用缺少数据库连接")
	}
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" || len(ownerType) > resourceRefMaxOwnerTypeLen || len(ownerID) > resourceRefMaxOwnerIDLen {
		return nil
	}
	cleaned := normalizeResourceReferenceIDs(resourceIDs)
	if len(cleaned) == 0 {
		return tx.Exec(`DELETE FROM resource_references WHERE owner_type = ? AND owner_id = ?`, ownerType, ownerID).Error
	}
	var existing []string
	if err := tx.Table("resource_references").
		Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).
		Pluck("resource_id", &existing).Error; err != nil {
		return err
	}
	existingSet := make(map[string]struct{}, len(existing))
	for _, id := range existing {
		existingSet[id] = struct{}{}
	}
	wantedSet := make(map[string]struct{}, len(cleaned))
	toInsert := make([]string, 0, len(cleaned))
	for _, id := range cleaned {
		wantedSet[id] = struct{}{}
		if _, exists := existingSet[id]; !exists {
			toInsert = append(toInsert, id)
		}
	}
	toDelete := make([]string, 0)
	for _, id := range existing {
		if _, keep := wantedSet[id]; !keep {
			toDelete = append(toDelete, id)
		}
	}
	if len(toDelete) > 0 {
		if err := tx.Exec(
			`DELETE FROM resource_references WHERE owner_type = ? AND owner_id = ? AND resource_id IN ?`,
			ownerType, ownerID, toDelete,
		).Error; err != nil {
			return err
		}
	}
	if len(toInsert) == 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	trimmedUser := normalizeResourceRefUserID(userID)
	rows := make([]resourceReferenceRow, 0, len(toInsert))
	for _, resID := range toInsert {
		rows = append(rows, resourceReferenceRow{
			ID:         "rref_" + uuid.NewString(),
			ResourceID: resID,
			OwnerType:  ownerType,
			OwnerID:    ownerID,
			UserID:     trimmedUser,
			CreatedAt:  now,
		})
	}
	return tx.Table("resource_references").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_type"}, {Name: "owner_id"}, {Name: "resource_id"}},
		DoNothing: true,
	}).CreateInBatches(&rows, resourceRefInsertBatchSize).Error
}

// ReplaceBatchResourceReferencesTx 在调用方事务 tx 内批量替换同类型多个引用方的结构化资源引用。
// 适用于历史记录批量 upsert 等场景，单次 DELETE + 批量 ON CONFLICT INSERT 消除循环 N 次写库。
func ReplaceBatchResourceReferencesTx(tx *gorm.DB, ownerType, userID string, byOwner map[string][]string, now time.Time) error {
	if tx == nil {
		return errors.New("批量同步资源引用缺少数据库连接")
	}
	ownerType = strings.TrimSpace(ownerType)
	if ownerType == "" || len(ownerType) > resourceRefMaxOwnerTypeLen || len(byOwner) == 0 {
		return nil
	}
	ownerIDs := make([]string, 0, len(byOwner))
	for ownerID := range byOwner {
		trimmed := strings.TrimSpace(ownerID)
		if trimmed == "" || len(trimmed) > resourceRefMaxOwnerIDLen {
			continue
		}
		ownerIDs = append(ownerIDs, trimmed)
	}
	if len(ownerIDs) == 0 {
		return nil
	}
	sort.Strings(ownerIDs)
	if err := tx.Exec(`DELETE FROM resource_references WHERE owner_type = ? AND owner_id IN ?`, ownerType, ownerIDs).Error; err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	trimmedUser := normalizeResourceRefUserID(userID)
	rows := make([]resourceReferenceRow, 0)
	for _, ownerID := range ownerIDs {
		for _, resID := range normalizeResourceReferenceIDs(byOwner[ownerID]) {
			rows = append(rows, resourceReferenceRow{
				ID:         "rref_" + uuid.NewString(),
				ResourceID: resID,
				OwnerType:  ownerType,
				OwnerID:    ownerID,
				UserID:     trimmedUser,
				CreatedAt:  now,
			})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Table("resource_references").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_type"}, {Name: "owner_id"}, {Name: "resource_id"}},
		DoNothing: true,
	}).CreateInBatches(&rows, resourceRefInsertBatchSize).Error
}

// DeleteResourceReferencesByOwnerTx 在调用方事务 tx 内删除单个引用方的全部结构化资源引用。
func DeleteResourceReferencesByOwnerTx(tx *gorm.DB, ownerType, ownerID string) error {
	if tx == nil {
		return errors.New("删除资源引用缺少数据库连接")
	}
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return nil
	}
	return tx.Exec(`DELETE FROM resource_references WHERE owner_type = ? AND owner_id = ?`, ownerType, ownerID).Error
}

// DeleteResourceReferencesByOwnersTx 在调用方事务 tx 内批量删除一组引用方的结构化资源引用。
func DeleteResourceReferencesByOwnersTx(tx *gorm.DB, ownerType string, ownerIDs []string) error {
	if tx == nil {
		return errors.New("批量删除资源引用缺少数据库连接")
	}
	ownerType = strings.TrimSpace(ownerType)
	if ownerType == "" {
		return nil
	}
	cleaned := make([]string, 0, len(ownerIDs))
	seen := make(map[string]struct{}, len(ownerIDs))
	for _, id := range ownerIDs {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > resourceRefMaxOwnerIDLen {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil
	}
	return tx.Exec(`DELETE FROM resource_references WHERE owner_type = ? AND owner_id IN ?`, ownerType, cleaned).Error
}

func normalizeResourceReferenceIDs(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || len(id) > resourceRefMaxResourceIDLen {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func normalizeResourceRefUserID(userID string) string {
	userID = strings.TrimSpace(userID)
	if len(userID) > resourceRefMaxUserIDLen {
		return ""
	}
	return userID
}
