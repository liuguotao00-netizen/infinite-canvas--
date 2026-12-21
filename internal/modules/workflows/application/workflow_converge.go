package application

import (
	"context"
	"time"

	generationsvc "mfncanvas/internal/modules/generation/service"
)

// ConvergeDueWorkflowTasks 在无页面轮询时仍推进已提交的 RunningHub/ComfyUI 任务。
// 与用户 GetWorkflowTask 共用同一查询/终态路径，靠状态 CAS 避免二次提交。
func (svc Service) ConvergeDueWorkflowTasks(ctx context.Context) error {
	rows, err := generationsvc.ListDueWorkflowTasks(svc.store, time.Now(), 50)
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
