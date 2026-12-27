package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	agentrepository "mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/shared/agentbudget"
)

// TurnBudgetLimits 是服务端轮次预算只读快照，供生成任务切线/确认时复核本轮授权范围与有效期。
type TurnBudgetLimits struct {
	MaxCreditsMicrocredits int64
	MaxGenerationTasks     int
	MaxVideoSeconds        int
	ExpiresAt              time.Time
}

// LookupTurnBudgetLimits 按账号与轮次 ID 读取外部预算记录或 API Run 的授权上限；
// 无轮次归属返回 found=false；读取失败必须显式返回，不得当作无约束放行。
func LookupTurnBudgetLimits(tx *gorm.DB, userID, agentTurnID string) (TurnBudgetLimits, bool, error) {
	if tx == nil {
		return TurnBudgetLimits{}, false, errors.New("缺少数据库连接")
	}
	userID = strings.TrimSpace(userID)
	agentTurnID = strings.TrimSpace(agentTurnID)
	if userID == "" || agentTurnID == "" {
		return TurnBudgetLimits{}, false, nil
	}
	ctx := context.Background()
	if tx.Statement != nil && tx.Statement.Context != nil {
		ctx = tx.Statement.Context
	}
	repo := agentrepository.New(tx)
	budget, found, err := repo.FindLatestTurnBudgetByUserAndTurn(ctx, userID, agentTurnID)
	if err != nil {
		return TurnBudgetLimits{}, false, err
	}
	if found && budget != nil {
		return TurnBudgetLimits{
			MaxCreditsMicrocredits: budget.MaxCreditsMicrocredits,
			MaxGenerationTasks:     budget.MaxGenerationTasks,
			MaxVideoSeconds:        budget.MaxVideoSeconds,
			ExpiresAt:              budget.ExpiresAt,
		}, true, nil
	}
	run, found, err := repo.FindLatestRunByUserAndTurn(ctx, userID, agentTurnID)
	if err != nil || !found || run == nil {
		return TurnBudgetLimits{}, false, err
	}
	micro, convErr := agentbudget.CreditsToMicrocredits(run.MaxCredits)
	if convErr != nil {
		return TurnBudgetLimits{}, false, convErr
	}
	limits := TurnBudgetLimits{
		MaxCreditsMicrocredits: micro,
		MaxGenerationTasks:     run.MaxGenerationTasks,
		MaxVideoSeconds:        run.MaxVideoSeconds,
	}
	if run.BudgetExpiresAt != nil {
		limits.ExpiresAt = *run.BudgetExpiresAt
	}
	return limits, true, nil
}
