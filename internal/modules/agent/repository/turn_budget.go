package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	agentmodel "mfncanvas/internal/modules/agent/model"
)

// GetTurnBudget 读取外部轮次预算记录；作用域不存在返回 (nil,false,nil)。
func (s *Store) GetTurnBudget(ctx context.Context, scopeKey string) (*agentmodel.TurnBudget, bool, error) {
	var row agentmodel.TurnBudget
	err := s.db.WithContext(ctx).Where("scope_key = ?", scopeKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

// GetTurnBudgetForUpdate 在事务内锁定预算记录，串行化同会话的并发外部提案与收紧。
func (s *Store) GetTurnBudgetForUpdate(ctx context.Context, scopeKey string) (*agentmodel.TurnBudget, bool, error) {
	var row agentmodel.TurnBudget
	query := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("scope_key = ?", scopeKey)
	err := query.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

// CreateTurnBudgetIfAbsent 以唯一主键保证同作用域只有一条服务端签发记录；并发创建由唯一约束收敛。
func (s *Store) CreateTurnBudgetIfAbsent(ctx context.Context, budget *agentmodel.TurnBudget) (bool, error) {
	created := false
	err := s.Transaction(ctx, func(tx *Store) error {
		if err := ensureConversationNotDeletedTx(ctx, tx.db, budget.UserID, budget.ProjectID, budget.ConversationID); err != nil {
			return err
		}
		res := tx.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(budget)
		if res.Error != nil {
			if isUniqueViolation(res.Error) {
				return nil
			}
			return res.Error
		}
		created = res.RowsAffected == 1
		return nil
	})
	return created, err
}

// UpdateTurnBudgetCAS 以版本 CAS 更新预算记录；版本不一致返回 false 由调用方重读。
func (s *Store) UpdateTurnBudgetCAS(ctx context.Context, scopeKey string, expectedVersion int64, updates map[string]any) (bool, error) {
	updates["updated_at"] = time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&agentmodel.TurnBudget{}).
		Where("scope_key = ? AND version = ?", scopeKey, expectedVersion).Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// FindLatestTurnBudgetByUserAndTurn 按账号与轮次 ID 查询最近更新的外部轮次预算记录；不存在返回 (nil,false,nil)。
func (s *Store) FindLatestTurnBudgetByUserAndTurn(ctx context.Context, userID, agentTurnID string) (*agentmodel.TurnBudget, bool, error) {
	var budget agentmodel.TurnBudget
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND agent_turn_id = ?", userID, agentTurnID).
		Order("updated_at desc").First(&budget).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &budget, true, nil
}

// FindLatestRunByUserAndTurn 按账号与轮次 ID 查询最近创建的 API AgentRun 记录；不存在返回 (nil,false,nil)。
func (s *Store) FindLatestRunByUserAndTurn(ctx context.Context, userID, agentTurnID string) (*agentmodel.AgentRun, bool, error) {
	var run agentmodel.AgentRun
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND agent_turn_id = ?", userID, agentTurnID).
		Order("created_at desc").First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &run, true, nil
}
