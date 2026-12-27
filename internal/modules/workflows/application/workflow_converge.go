package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	generationsvc "mfncanvas/internal/modules/generation/service"
)

const (
	workflowConvergeLease        = 30 * time.Second
	workflowConvergePollInterval = 5 * time.Second
)

// ConvergeDueWorkflowTasks 在无页面轮询时仍推进已提交的 RunningHub/ComfyUI 任务：
// 先在单事务内通过 FOR UPDATE SKIP LOCKED 认领并推进租约与下次轮询时间，
// 事务提交后再逐条在事务外回查上游，与用户 GetWorkflowTask 共用同一状态 CAS 路径。
func (svc Service) ConvergeDueWorkflowTasks(ctx context.Context) error {
	owner := "workflow-converge-" + uuid.NewString()
	rows, err := generationsvc.ClaimDueWorkflowTasks(svc.store, owner, workflowConvergeLease, workflowConvergePollInterval, time.Now(), 50)
	if err != nil {
		return err
	}
	for i := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		row := rows[i]
		if _, queryErr := svc.GetWorkflowTask(svc.store, ctx, Actor{ID: row.UserID}, row.ID); queryErr != nil && ctx.Err() == nil {
			continue
		}
	}
	return nil
}

// RunWorkflowResultConvergence 供 Lifecycle 托管的后台结果收敛循环。
func (svc Service) RunWorkflowResultConvergence(ctx context.Context) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := svc.ConvergeDueWorkflowTasks(ctx); err != nil && ctx.Err() == nil {
			_ = err
		}
		if ctx.Err() != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
