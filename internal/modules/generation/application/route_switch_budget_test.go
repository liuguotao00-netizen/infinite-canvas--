package application

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestValidateRouteSwitchTurnBudgetRechecksTaskAndVideoSecondLimits(t *testing.T) {
	store := testdb.OpenTestDB(t)
	limits := generationdto.TurnBudgetLimits{
		MaxCreditsMicrocredits: 20_000_000,
		MaxGenerationTasks:     1,
		MaxVideoSeconds:        5,
		ExpiresAt:              time.Now().UTC().Add(time.Hour),
	}
	svc := New(store, Deps{
		Agent: AgentDeps{
			TurnBudgetLimits: func(*gorm.DB, string, string) (generationdto.TurnBudgetLimits, bool, error) {
				return limits, true, nil
			},
		},
		Billing: BillingDeps{
			HeldCreditsForAgentTurn: func(*gorm.DB, string, string) (int64, error) { return 0, nil },
		},
	})
	now := time.Now()
	for index, row := range []generationmodel.Task{
		{
			ID: "task-budget-1", UserID: "u1", IdempotencyKey: "budget-1", RequestHash: "h1",
			ExecutionKind: generationdto.ExecutionKindStandard, Type: "canvas_video", Status: taskstate.TaskStatusSucceeded,
			AgentTurnID: "turn-budget", VideoSeconds: 5, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "task-budget-2", UserID: "u1", IdempotencyKey: "budget-2", RequestHash: "h2",
			ExecutionKind: generationdto.ExecutionKindStandard, Type: "canvas_video", Status: taskstate.TaskStatusSucceeded,
			AgentTurnID: "turn-budget", VideoSeconds: 5, CreatedAt: now.Add(time.Second), UpdatedAt: now,
		},
	} {
		if err := store.Create(&row).Error; err != nil {
			t.Fatalf("seed task %d: %v", index, err)
		}
	}
	current := generationdto.Task{ID: "task-current", UserID: "u1", AgentTurnID: "turn-budget"}
	err := svc.validateRouteSwitchTurnBudget(store, &current, 0)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("tasks/seconds limit err=%v", err)
	}
	// 放宽任务数与秒数后允许；积分增量超剩余预算仍拒绝。
	limits.MaxGenerationTasks = 2
	limits.MaxVideoSeconds = 10
	if err := svc.validateRouteSwitchTurnBudget(store, &current, 0); err != nil {
		t.Fatalf("within task/video limits err=%v", err)
	}
	svc.deps.Billing.HeldCreditsForAgentTurn = func(*gorm.DB, string, string) (int64, error) {
		return 18_000_000, nil
	}
	err = svc.validateRouteSwitchTurnBudget(store, &current, 4_000_000)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("credits delta over budget err=%v", err)
	}
	limits.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	err = svc.validateRouteSwitchTurnBudget(store, &current, 0)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("expired budget err=%v", err)
	}
}
