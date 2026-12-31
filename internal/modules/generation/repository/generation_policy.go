package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	generationmodel "mfncanvas/internal/modules/generation/model"
)

// DefaultGenerationPolicyRowID 是 generation_policies 单行策略表的固定主键。
const DefaultGenerationPolicyRowID = "generation_policy"

// GetGenerationPolicy 读取已持久化的生成前置策略记录；未初始化时返回 (zero, false, nil)。
func (store *Store) GetGenerationPolicy(ctx context.Context) (generationmodel.GenerationPolicy, bool, error) {
	if store == nil || store.db == nil {
		return generationmodel.GenerationPolicy{}, false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var row generationmodel.GenerationPolicy
	err := store.db.WithContext(ctx).Where("id = ?", DefaultGenerationPolicyRowID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return generationmodel.GenerationPolicy{}, false, nil
	}
	if err != nil {
		return generationmodel.GenerationPolicy{}, false, err
	}
	return row, true, nil
}

// GetGenerationPolicyForUpdateTx 在事务内以 FOR UPDATE 锁定策略行，确保修改 Endpoint 与加密密钥并发串行。
func (store *Store) GetGenerationPolicyForUpdateTx(ctx context.Context, tx *gorm.DB) (generationmodel.GenerationPolicy, bool, error) {
	if tx == nil {
		return generationmodel.GenerationPolicy{}, false, errors.New("锁定生成前置策略缺少事务连接")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var row generationmodel.GenerationPolicy
	err := tx.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", DefaultGenerationPolicyRowID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return generationmodel.GenerationPolicy{}, false, nil
	}
	if err != nil {
		return generationmodel.GenerationPolicy{}, false, err
	}
	return row, true, nil
}

// SaveGenerationPolicyTx 在调用方事务内 upsert 唯一的生成前置策略记录。
func (store *Store) SaveGenerationPolicyTx(ctx context.Context, tx *gorm.DB, policyJSON, updatedBy string, now time.Time) error {
	if tx == nil {
		return errors.New("保存生成前置策略缺少事务连接")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	row := generationmodel.GenerationPolicy{
		ID:         DefaultGenerationPolicyRowID,
		PolicyJSON: policyJSON,
		UpdatedBy:  updatedBy,
		UpdatedAt:  now.UTC(),
	}
	return tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"policy_json", "updated_by", "updated_at"}),
	}).Create(&row).Error
}
