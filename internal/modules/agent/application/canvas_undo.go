package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

func canvasSnapshotConflictError(message string) *kernel.AppError {
	return kernel.NewBusinessError(kernel.ReasonCanvasSnapshotConflict, message)
}

// canvasAttemptReceipt 持久化在 ExecutionAttempt.Receipt 中，既供自动执行路径还原 undo 回执，也保留向后兼容字段。
type canvasAttemptReceipt struct {
	Revision     int64                       `json:"revision"`
	MutationID   string                      `json:"mutationId"`
	ProjectTitle string                      `json:"projectTitle,omitempty"`
	Undo         *agentdto.CanvasUndoReceipt `json:"undo,omitempty"`
	UndoStatus   string                      `json:"undoStatus,omitempty"`
}

func snapshotHashOfProject(project agentdto.CanvasProjectSnapshot) string {
	doc := map[string]any{}
	for k, v := range project.Raw {
		doc[k] = v
	}
	if strings.TrimSpace(project.Title) != "" {
		doc["title"] = project.Title
	}
	if project.Nodes != nil {
		doc["nodes"] = project.Nodes
	}
	if project.Connections != nil {
		doc["connections"] = project.Connections
	}
	return canvascap.SnapshotHash(doc)
}

func hasSubmittedTaskInResult(result map[string]any) bool {
	if result == nil {
		return false
	}
	if submitted, ok := result["submitted"].(bool); ok && submitted {
		return true
	}
	if strings.TrimSpace(stringValue(result["taskId"])) != "" {
		return true
	}
	return false
}

// recordCanvasMutation 记录单步 Agent 画布写入突变并在可安全撤销时返回精确 CAS 撤销回执。
// 媒体工具、含已提交任务、前像超过 1MiB 被省略或前后语义哈希无变化时标为 not_undoable 且不下发 undo 回执。
func (s *Service) recordCanvasMutation(
	ctx context.Context,
	intent agentdto.ActionIntent,
	snap agentdto.CanvasSemanticSnapshotResult,
	result map[string]any,
) (*agentdto.CanvasUndoReceipt, error) {
	if strings.TrimSpace(intent.RunID) == "" || strings.TrimSpace(intent.CallID) == "" {
		return nil, nil
	}
	// 幂等保护：同一 Run+Step 若已记录则直接复用已有记录。
	existing, found, err := s.store.FindLatestCanvasMutationByRun(ctx, intent.UserID, intent.RunID)
	if err != nil {
		return nil, err
	}
	if found && existing != nil && existing.StepID == intent.CallID {
		if existing.Status == agentmodel.CanvasMutationStatusApplied && canvascap.IsValidSnapshotHash(existing.AfterSnapshotHash) {
			return &agentdto.CanvasUndoReceipt{
				RunID:                existing.RunID,
				CanvasID:             existing.CanvasID,
				StepID:               existing.StepID,
				ExpectedSnapshotHash: existing.AfterSnapshotHash,
			}, nil
		}
		return nil, nil
	}

	isMedia := agentservice.IsMediaTool(intent.Tool) || !agentservice.IsUndoableTool(intent.Tool)
	hasSubmittedTask := isMedia || hasSubmittedTaskInResult(result)
	undoable := !isMedia &&
		!hasSubmittedTask &&
		!snap.BeforeSemanticOmitted &&
		strings.TrimSpace(snap.BeforeSemanticJSON) != "" &&
		canvascap.IsValidSnapshotHash(snap.BeforeSnapshotHash) &&
		canvascap.IsValidSnapshotHash(snap.AfterSnapshotHash) &&
		snap.BeforeSnapshotHash != snap.AfterSnapshotHash

	status := agentmodel.CanvasMutationStatusNotUndoable
	beforeJSON := ""
	if undoable {
		status = agentmodel.CanvasMutationStatusApplied
		beforeJSON = snap.BeforeSemanticJSON
	}
	item := &agentmodel.AgentCanvasMutation{
		ID:                 "mut-" + uuid.NewString(),
		RunID:              intent.RunID,
		ConversationID:     intent.ConversationID,
		UserID:             intent.UserID,
		CanvasID:           intent.ProjectID,
		StepID:             intent.CallID,
		ToolName:           intent.Tool,
		BeforeSnapshotHash: snap.BeforeSnapshotHash,
		AfterSnapshotHash:  snap.AfterSnapshotHash,
		BeforeSemanticJSON: beforeJSON,
		HasSubmittedTask:   hasSubmittedTask,
		Status:             status,
		CreatedAt:          time.Now().UTC(),
	}
	if err := s.store.CreateCanvasMutation(ctx, item); err != nil {
		return nil, err
	}
	if !undoable {
		return nil, nil
	}
	return &agentdto.CanvasUndoReceipt{
		RunID:                item.RunID,
		CanvasID:             item.CanvasID,
		StepID:               item.StepID,
		ExpectedSnapshotHash: item.AfterSnapshotHash,
	}, nil
}

// recordMediaMutationNotUndoable 在媒体任务建单提交成功后登记不可撤销的画布突变边界，
// 防止后续试图越过媒体步骤撤销同一 Run 更早期的文本/布局步骤。
func (s *Service) recordMediaMutationNotUndoable(ctx context.Context, intent agentdto.ActionIntent) {
	if strings.TrimSpace(intent.RunID) == "" || strings.TrimSpace(intent.CallID) == "" {
		return
	}
	existing, found, err := s.store.FindLatestCanvasMutationByRun(ctx, intent.UserID, intent.RunID)
	if err != nil || (found && existing != nil && existing.StepID == intent.CallID) {
		return
	}
	_ = s.store.CreateCanvasMutation(ctx, &agentmodel.AgentCanvasMutation{
		ID:                 "mut-" + uuid.NewString(),
		RunID:              intent.RunID,
		ConversationID:     intent.ConversationID,
		UserID:             intent.UserID,
		CanvasID:           intent.ProjectID,
		StepID:             intent.CallID,
		ToolName:           intent.Tool,
		BeforeSnapshotHash: "",
		AfterSnapshotHash:  "",
		BeforeSemanticJSON: "",
		HasSubmittedTask:   true,
		Status:             agentmodel.CanvasMutationStatusNotUndoable,
		CreatedAt:          time.Now().UTC(),
	})
}

// UndoCanvasStep 执行 POST /api/v1/agent/runs/:id/undo：
// 1. 强校验 stepId、64 位 hex expectedSnapshotHash、账号活跃、Run 归属（允许已终态 Run 撤销，不耦合 PermissionVersion）；
// 2. 仅允许撤销该 Run 最新一条画布变更；重复撤销且当前画布哈希等于实际落库撤销哈希（undoneSnapshotHash 或 beforeSnapshotHash）时幂等成功返回；
// 3. 经 CanvasPort.UndoSemanticSnapshot 执行最外层 WithQuota 锁序、事务内原子 AgentBusy 校验与双哈希 CAS 仅回滚语义字段（保留聊天/视口/UI 面板）；
// 4. CAS 标 undone 并记录实际落库 finalHash，以终态安全方式追加 canvas_undone 事件（不改 Run 终态、不走拒终态的 withFencedRunTxStore）。
func (s *Service) UndoCanvasStep(ctx context.Context, userID, runID string, req agentdto.UndoCanvasStepRequest) (agentdto.UndoCanvasStepResponse, error) {
	var zero agentdto.UndoCanvasStepResponse
	runID = strings.TrimSpace(runID)
	stepID := strings.TrimSpace(req.StepID)
	expectedHash := strings.TrimSpace(req.ExpectedSnapshotHash)
	reason := strings.TrimSpace(req.Reason)
	if runID == "" || stepID == "" {
		return zero, kernel.BadRequest("runId 与 stepId 不能为空")
	}
	if !canvascap.IsValidSnapshotHash(expectedHash) {
		return zero, kernel.BadRequest("expectedSnapshotHash 必须为 64 位小写十六进制哈希")
	}
	if utf8.RuneCountInString(reason) > 500 {
		return zero, kernel.BadRequest("撤销原因长度不能超过 500 字符")
	}
	if err := s.requireActiveAccount(ctx, userID); err != nil {
		return zero, err
	}
	if s.ports.Workspace.Canvas == nil {
		return zero, errors.New("画布服务未配置")
	}
	run, found, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return zero, err
	}
	if !found || run == nil || run.UserID != userID {
		return zero, kernel.NotFound("运行记录不存在")
	}
	if err := s.checkProjectAccess(ctx, userID, run.ProjectID); err != nil {
		return zero, err
	}
	mutation, found, err := s.store.FindLatestCanvasMutationByRun(ctx, userID, runID)
	if err != nil {
		return zero, err
	}
	if !found || mutation == nil {
		return zero, kernel.NotFound("该运行记录没有可撤销的画布变更")
	}
	if mutation.StepID != stepID {
		return zero, kernel.NewBusinessError(kernel.ReasonConflict, "仅允许撤销当前运行最新的一步画布变更")
	}
	if mutation.Status == agentmodel.CanvasMutationStatusUndone {
		snap, getErr := s.ports.Workspace.Canvas.GetProject(ctx, userID, mutation.CanvasID)
		if getErr != nil {
			return zero, getErr
		}
		expectedUndoneHash := kernel.FirstNonEmpty(mutation.UndoneSnapshotHash, mutation.BeforeSnapshotHash)
		if snapshotHashOfProject(snap) == expectedUndoneHash {
			return agentdto.UndoCanvasStepResponse{
				Accepted:     true,
				CanvasID:     mutation.CanvasID,
				StepID:       mutation.StepID,
				SnapshotHash: expectedUndoneHash,
				Revision:     snap.Revision,
			}, nil
		}
		return zero, canvasSnapshotConflictError("画布已有后续变更，无法重复确认此撤销")
	}
	if mutation.Status == agentmodel.CanvasMutationStatusNotUndoable || mutation.HasSubmittedTask || strings.TrimSpace(mutation.BeforeSemanticJSON) == "" {
		return zero, kernel.NewBusinessError(kernel.ReasonConflict, "该步骤不支持撤销")
	}
	if mutation.Status != agentmodel.CanvasMutationStatusApplied {
		return zero, kernel.NewBusinessError(kernel.ReasonConflict, "当前步骤状态不支持撤销")
	}
	if expectedHash != mutation.AfterSnapshotHash {
		return zero, canvasSnapshotConflictError("画布快照哈希与该步骤不匹配，无法撤销")
	}
	// 崩溃幂等自愈（P2-2）：若前次撤销已成功落盘画布但未及标 undone，当前画布哈希已等于 BeforeSnapshotHash 且不同于 AfterSnapshotHash 时自动补标 undone 并幂等返回成功。
	if currentSnap, snapErr := s.ports.Workspace.Canvas.GetProject(ctx, userID, mutation.CanvasID); snapErr == nil {
		curHash := snapshotHashOfProject(currentSnap)
		if curHash == mutation.BeforeSnapshotHash && curHash != mutation.AfterSnapshotHash {
			now := time.Now().UTC()
			_, _ = s.store.MarkCanvasMutationUndoneCAS(ctx, mutation.ID, curHash, now)
			return agentdto.UndoCanvasStepResponse{
				Accepted:     true,
				CanvasID:     mutation.CanvasID,
				StepID:       mutation.StepID,
				SnapshotHash: curHash,
				Revision:     currentSnap.Revision,
			}, nil
		}
	}

	// 将活跃 Agent 活动校验注入画布写锁事务内部（LockCanvasOwnerTx + LockCanvasMutation 之后），彻底消灭 TOCTOU。
	checkBusyTx := func(unit any) error {
		busyProjects, busyErr := s.BusyProjectsInTx(ctx, unit, userID, []string{mutation.CanvasID})
		if busyErr != nil {
			return busyErr
		}
		if len(busyProjects) > 0 {
			return kernel.NewBusinessError(kernel.ReasonCanvasAgentBusy, "画布存在进行中的 Agent 活动，请等待结束后再撤销")
		}
		return nil
	}
	undoRes, err := s.ports.Workspace.Canvas.UndoSemanticSnapshot(
		ctx,
		userID,
		mutation.CanvasID,
		expectedHash,
		mutation.BeforeSnapshotHash,
		mutation.BeforeSemanticJSON,
		checkBusyTx,
	)
	if err != nil {
		return zero, err
	}
	s.invalidateReadCache(runID)

	finalHash := kernel.FirstNonEmpty(undoRes.CurrentSnapshotHash, mutation.BeforeSnapshotHash)
	undoneAt := time.Now().UTC()
	changed, err := s.store.MarkCanvasMutationUndoneCAS(ctx, mutation.ID, finalHash, undoneAt)
	if err != nil {
		return zero, err
	}
	if changed {
		if eventErr := s.appendTerminalSafeEvent(ctx, runID, agentdto.EventCanvasUndone, agentdto.CanvasUndonePayload{
			CanvasID:     mutation.CanvasID,
			StepID:       mutation.StepID,
			SnapshotHash: finalHash,
			Revision:     undoRes.Revision,
			Reason:       reason,
		}); eventErr != nil {
			s.logger.Warn("append canvas_undone event failed", "run_id", runID, "step_id", mutation.StepID, "err", eventErr)
		}
	}
	return agentdto.UndoCanvasStepResponse{
		Accepted:     true,
		CanvasID:     mutation.CanvasID,
		StepID:       mutation.StepID,
		SnapshotHash: finalHash,
		Revision:     undoRes.Revision,
	}, nil
}

// appendTerminalSafeEvent 在不修改 Run 状态/租约/revision 的前提下，按 Run 行锁 + max(seq)+1 原子追加事件并广播。
// 专为已终态 Run 上追加 canvas_undone 等审计/同步事件设计，绝不触发 withFencedRunTxStore 的 ErrRunClosed 拒绝。
func (s *Service) appendTerminalSafeEvent(ctx context.Context, runID, kind string, payload any) error {
	normalized := agentservice.NormalizeEventKind(kind)
	committed := false
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if err := tx.LockRunForEvents(ctx, runID); err != nil {
			return err
		}
		run, found, err := tx.GetRun(ctx, runID)
		if err != nil {
			return err
		}
		if !found || run == nil {
			return gorm.ErrRecordNotFound
		}
		nextSeq, err := tx.NextEventSequence(ctx, runID)
		if err != nil {
			return err
		}
		event := &agentdto.AgentRunEvent{
			RunID:       run.ID,
			Sequence:    nextSeq,
			Kind:        normalized,
			PayloadJSON: marshalEventPayload(normalized, payload),
			CreatedAt:   time.Now().UTC(),
		}
		if err := tx.AppendEvent(ctx, event); err != nil {
			return err
		}
		committed = true
		return nil
	})
	if err != nil {
		return err
	}
	if committed {
		s.broker.Publish(runID)
	}
	return nil
}

func parseCanvasUndoReceipt(raw any) *agentdto.CanvasUndoReceipt {
	if raw == nil {
		return nil
	}
	if receipt, ok := raw.(*agentdto.CanvasUndoReceipt); ok {
		if receipt != nil && receipt.RunID != "" && receipt.CanvasID != "" && receipt.StepID != "" && canvascap.IsValidSnapshotHash(receipt.ExpectedSnapshotHash) {
			cloned := *receipt
			return &cloned
		}
		return nil
	}
	if receipt, ok := raw.(agentdto.CanvasUndoReceipt); ok {
		if receipt.RunID != "" && receipt.CanvasID != "" && receipt.StepID != "" && canvascap.IsValidSnapshotHash(receipt.ExpectedSnapshotHash) {
			return &receipt
		}
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var receipt agentdto.CanvasUndoReceipt
	if json.Unmarshal(encoded, &receipt) != nil {
		return nil
	}
	if receipt.RunID == "" || receipt.CanvasID == "" || receipt.StepID == "" || !canvascap.IsValidSnapshotHash(receipt.ExpectedSnapshotHash) {
		return nil
	}
	return &receipt
}
