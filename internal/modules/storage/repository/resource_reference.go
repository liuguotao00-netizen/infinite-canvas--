package repository

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
)

const maxResourceReferenceQueryLimit = 500

// applyTxContext 仅在调用方提供了真实请求上下文（或外层事务未绑定上下文）时附加 ctx，
// 避免 context.Background() 覆盖外层事务已携带的超时/取消上下文。
func applyTxContext(db *gorm.DB, ctx context.Context) *gorm.DB {
	if db == nil || ctx == nil {
		return db
	}
	if db.Statement != nil && db.Statement.Context != nil && ctx == context.Background() {
		return db
	}
	return db.WithContext(ctx)
}

// ReplaceResourceReferencesTx 在调用方事务内幂等替换指定引用方（owner_type + owner_id）关联的全部资源引用。
func (store *Store) ReplaceResourceReferencesTx(ctx context.Context, tx *gorm.DB, ownerType, ownerID, userID string, resourceIDs []string, now time.Time) error {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	userID = strings.TrimSpace(userID)
	if ownerType == "" || ownerID == "" {
		return nil
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	db = applyTxContext(db, ctx)
	if err := db.Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).
		Delete(&storagemodel.ResourceReference{}).Error; err != nil {
		return err
	}
	cleaned := uniqueTrimmedResourceRefIDs(resourceIDs)
	if len(cleaned) == 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows := make([]storagemodel.ResourceReference, 0, len(cleaned))
	for _, resourceID := range cleaned {
		rows = append(rows, storagemodel.ResourceReference{
			ID:         "rref_" + uuid.NewString(),
			ResourceID: resourceID,
			OwnerType:  ownerType,
			OwnerID:    ownerID,
			UserID:     userID,
			CreatedAt:  now,
		})
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "owner_type"}, {Name: "owner_id"}, {Name: "resource_id"}},
		DoNothing: true,
	}).Create(&rows).Error
}

// DeleteResourceReferencesByOwnerTx 删除单个引用方的全部结构化资源引用。
func (store *Store) DeleteResourceReferencesByOwnerTx(ctx context.Context, tx *gorm.DB, ownerType, ownerID string) error {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return nil
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	db = applyTxContext(db, ctx)
	return db.Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).
		Delete(&storagemodel.ResourceReference{}).Error
}

// DeleteResourceReferencesByOwnersTx 批量删除一组引用方的结构化资源引用。
func (store *Store) DeleteResourceReferencesByOwnersTx(ctx context.Context, tx *gorm.DB, ownerType string, ownerIDs []string) error {
	ownerType = strings.TrimSpace(ownerType)
	cleaned := uniqueTrimmedResourceRefIDs(ownerIDs)
	if ownerType == "" || len(cleaned) == 0 {
		return nil
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	db = applyTxContext(db, ctx)
	return db.Where("owner_type = ? AND owner_id IN ?", ownerType, cleaned).
		Delete(&storagemodel.ResourceReference{}).Error
}

// DeleteResourceReferencesByResourcesAndOwnerTypesTx 在调用方事务内按资源 ID 与引用类型删除指定用户的结构化引用，
// 供强删素材释放资源时同事务剥离本用户画布/画布历史版本及已终态历史任务引用，避免删除 worker 被失效索引永久阻塞。
func (store *Store) DeleteResourceReferencesByResourcesAndOwnerTypesTx(
	ctx context.Context,
	tx *gorm.DB,
	userID string,
	resourceIDs []string,
	ownerTypes []string,
) error {
	userID = strings.TrimSpace(userID)
	cleanedIDs := uniqueTrimmedResourceRefIDs(resourceIDs)
	cleanedTypes := uniqueTrimmedResourceRefIDs(ownerTypes)
	if userID == "" || len(cleanedIDs) == 0 || len(cleanedTypes) == 0 {
		return nil
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	db = applyTxContext(db, ctx)
	return db.Where("user_id = ? AND resource_id IN ? AND owner_type IN ?", userID, cleanedIDs, cleanedTypes).
		Delete(&storagemodel.ResourceReference{}).Error
}

// DeleteResourceReferencesByUserAndOwnerTypesTx 在调用方事务内按用户与引用类型批量删除结构化资源引用，
// 供删号/注销级联清理角色卡、商品卡、个人音色等附属实体索引使用。
func (store *Store) DeleteResourceReferencesByUserAndOwnerTypesTx(
	ctx context.Context,
	tx *gorm.DB,
	userID string,
	ownerTypes []string,
) error {
	userID = strings.TrimSpace(userID)
	cleanedTypes := uniqueTrimmedResourceRefIDs(ownerTypes)
	if userID == "" || len(cleanedTypes) == 0 {
		return nil
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	db = applyTxContext(db, ctx)
	return db.Where("user_id = ? AND owner_type IN ?", userID, cleanedTypes).
		Delete(&storagemodel.ResourceReference{}).Error
}

// ListResourceReferencesByResourcesAndOwnerTypesTx 在调用方事务内按用户、资源集合与多个引用类型查询结构化引用明细，
// 供 AssetUseGuard 检查素材是否仍被角色卡/商品卡/个人音色等实体占用。
func (store *Store) ListResourceReferencesByResourcesAndOwnerTypesTx(
	ctx context.Context,
	tx *gorm.DB,
	userID string,
	resourceIDs []string,
	ownerTypes []string,
	limit int,
) ([]storagedto.ResourceReference, error) {
	cleanedIDs := uniqueTrimmedResourceRefIDs(resourceIDs)
	cleanedTypes := uniqueTrimmedResourceRefIDs(ownerTypes)
	if len(cleanedIDs) == 0 || len(cleanedTypes) == 0 {
		return []storagedto.ResourceReference{}, nil
	}
	if limit <= 0 || limit > maxResourceReferenceQueryLimit {
		limit = maxResourceReferenceQueryLimit
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return nil, err
	}
	db = applyTxContext(db, ctx)
	query := db.Model(&storagemodel.ResourceReference{}).
		Where("resource_id IN ? AND owner_type IN ?", cleanedIDs, cleanedTypes)
	if trimmedUser := strings.TrimSpace(userID); trimmedUser != "" {
		query = query.Where("user_id = ?", trimmedUser)
	}
	var rows []storagemodel.ResourceReference
	if err := query.Order("resource_id ASC, owner_type ASC, owner_id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]storagedto.ResourceReference, len(rows))
	for i, row := range rows {
		out[i] = storagedto.ResourceReference(row)
	}
	return out, nil
}

// ListResourceReferencesByResources 按 (resource_id, user_id) 复合索引批量查询结构化引用记录，
// ownerType 或 userID 为空表示不过滤该维度，结果受安全上限约束。
func (store *Store) ListResourceReferencesByResources(ctx context.Context, userID, ownerType string, resourceIDs []string, limit int) ([]storagedto.ResourceReference, error) {
	return store.ListResourceReferencesByResourcesTx(ctx, store.DB(), userID, ownerType, resourceIDs, limit)
}

// ListResourceReferencesByResourcesTx 在调用方事务内按 (resource_id, user_id) 复合索引批量查询结构化引用记录。
func (store *Store) ListResourceReferencesByResourcesTx(ctx context.Context, tx *gorm.DB, userID, ownerType string, resourceIDs []string, limit int) ([]storagedto.ResourceReference, error) {
	cleaned := uniqueTrimmedResourceRefIDs(resourceIDs)
	if len(cleaned) == 0 {
		return []storagedto.ResourceReference{}, nil
	}
	if limit <= 0 || limit > maxResourceReferenceQueryLimit {
		limit = maxResourceReferenceQueryLimit
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return nil, err
	}
	db = applyTxContext(db, ctx)
	query := db.Model(&storagemodel.ResourceReference{}).Where("resource_id IN ?", cleaned)
	if trimmedUser := strings.TrimSpace(userID); trimmedUser != "" {
		query = query.Where("user_id = ?", trimmedUser)
	}
	if trimmedType := strings.TrimSpace(ownerType); trimmedType != "" {
		query = query.Where("owner_type = ?", trimmedType)
	}
	var rows []storagemodel.ResourceReference
	if err := query.Order("created_at desc, id desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]storagedto.ResourceReference, len(rows))
	for i, row := range rows {
		out[i] = storagedto.ResourceReference(row)
	}
	return out, nil
}

// BlockedResourceIDs 使用单一 SQL EXISTS 判定给定资源集合中哪些仍存在阻断性业务引用，
// 不受每资源条数截断影响（彻底消除 perResourceLimit=50 漏判）。
// 当 ignoreUserID 与 ignoreOwnerTypes 均非空时，自动忽略该用户自身的指定引用类型（用于素材强删跳过本人画布/历史任务引用，
// 同时仍严格保护其他用户的同类型引用与所有非忽略类型引用）。
func (store *Store) BlockedResourceIDs(
	ctx context.Context,
	tx *gorm.DB,
	resourceIDs []string,
	ownerTypes []string,
	ignoreUserID string,
	ignoreOwnerTypes []string,
) (map[string]bool, error) {
	cleanedIDs := uniqueTrimmedResourceRefIDs(resourceIDs)
	blocked := make(map[string]bool, len(cleanedIDs))
	if len(cleanedIDs) == 0 {
		return blocked, nil
	}
	db, err := store.queryDB(tx)
	if err != nil {
		return nil, err
	}
	db = applyTxContext(db, ctx)
	cleanedTypes := uniqueTrimmedResourceRefIDs(ownerTypes)
	ignoreUserID = strings.TrimSpace(ignoreUserID)
	cleanedIgnoreTypes := uniqueTrimmedResourceRefIDs(ignoreOwnerTypes)

	var (
		query strings.Builder
		args  []any
	)
	query.WriteString(`SELECT candidate.id AS resource_id FROM (SELECT DISTINCT resource_id AS id FROM resource_references WHERE resource_id IN ?) AS candidate WHERE EXISTS (SELECT 1 FROM resource_references rr WHERE rr.resource_id = candidate.id`)
	args = append(args, cleanedIDs)
	if len(cleanedTypes) > 0 {
		query.WriteString(` AND rr.owner_type IN ?`)
		args = append(args, cleanedTypes)
	}
	if ignoreUserID != "" && len(cleanedIgnoreTypes) > 0 {
		query.WriteString(` AND NOT (rr.user_id = ? AND rr.owner_type IN ?)`)
		args = append(args, ignoreUserID, cleanedIgnoreTypes)
	}
	query.WriteString(`)`)

	var matched []string
	if err := db.Raw(query.String(), args...).Scan(&matched).Error; err != nil {
		return nil, err
	}
	for _, id := range matched {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			blocked[trimmed] = true
		}
	}
	return blocked, nil
}

func uniqueTrimmedResourceRefIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
