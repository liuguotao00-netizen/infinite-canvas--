package mediabatch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// reconcileSubmittingViaPort 是 submitting 过渡态条目对账的内置权威实现：
// 按已落盘的 ClientTaskID 幂等查单，避免重复建单。
func (r *Runner) reconcileSubmittingViaPort(ctx context.Context, batch *agentmodel.MediaBatch, item *BatchItem) (string, string, string, bool, bool, error) {
	if r.media == nil {
		return "", "", "提交中断且媒体服务未配置，请重试", false, false, errors.New("媒体服务未配置")
	}
	clientTaskID := strings.TrimSpace(item.ClientTaskID)
	if clientTaskID == "" {
		return "", "", "提交中断且缺少幂等键，未生成任务", false, false, nil
	}
	taskID, err := r.media.AgentMediaTaskID(ctx, batch.UserID, batch.ProjectID, item.NodeID, clientTaskID)
	if err != nil {
		return "", "", "", false, false, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return "", "", "提交中断，上游未创建任务，可重试", false, false, nil
	}
	if r.hooks.ObserveItem == nil {
		return taskID, "", "", false, true, nil
	}
	probe := *item
	probe.TaskID = taskID
	status, errMsg, done, obsErr := r.hooks.ObserveItem(ctx, batch, &probe)
	if obsErr != nil {
		// 已确认上游任务存在，至少先恢复为 submitted + taskID，避免重复建单。
		return taskID, "", "", false, true, nil
	}
	return taskID, status, errMsg, done, true, nil
}

// FinishBatchApproval 在批次进入 phase="done" 时同步收敛关联审批卡的 ActionAttempt，
// 彻底解除会话与画布删除时的 409 ErrPaymentUnresolved 死锁。
func (r *Runner) FinishBatchApproval(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem) {
	if r == nil || r.store == nil || batch == nil || strings.TrimSpace(batch.ApprovalID) == "" {
		return
	}
	cards, err := r.store.ActionCards(ctx, batch.UserID, batch.ProjectID, batch.ConversationID, batch.ApprovalID)
	if err != nil || len(cards) != 1 {
		return
	}
	card := cards[0]
	if card.Attempt.State == agentdto.AttemptStateCompleted || card.Attempt.State == agentdto.AttemptStateFailed || card.Attempt.State == agentdto.AttemptStateClosed {
		return
	}
	var succeeded, failed, cancelled int
	for _, it := range items {
		switch it.Status {
		case agentdto.MediaBatchItemSucceeded:
			succeeded++
		case agentdto.MediaBatchItemFailed:
			failed++
		case agentdto.MediaBatchItemCancelled:
			cancelled++
		}
	}
	targetState := agentdto.AttemptStateCompleted
	if failed > 0 && succeeded == 0 {
		targetState = agentdto.AttemptStateFailed
	}
	receipt, _ := json.Marshal(map[string]any{
		"batchId":   batch.ID,
		"phase":     batch.Phase,
		"total":     len(items),
		"succeeded": succeeded,
		"failed":    failed,
		"cancelled": cancelled,
	})
	if card.Attempt.State == agentdto.AttemptStateReady {
		_, _ = r.store.ClaimAction(ctx, card, time.Now().UTC())
	}
	if err := r.store.FinishAction(ctx, card.Attempt.ID, targetState, string(receipt)); err != nil {
		r.logger.Warn("finish media batch approval attempt failed", "batch_id", batch.ID, "approval_id", batch.ApprovalID, "err", err)
	}
}

func (r *Runner) finishBatchApprovalOrHook(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem) {
	if r.hooks.FinishBatchApproval != nil {
		r.hooks.FinishBatchApproval(ctx, batch, items)
		return
	}
	r.FinishBatchApproval(ctx, batch, items)
}
