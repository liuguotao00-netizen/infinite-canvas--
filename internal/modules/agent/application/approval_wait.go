package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/payment"
	agentwaiting "mfncanvas/internal/modules/agent/application/waiting"
	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

// createOrMoveApprovalWaitingTx 在审批动作落库的同一事务内登记/推进等待阶段；旧阶段不匹配时无操作。
func createOrMoveApprovalWaitingTx(ctx context.Context, tx *repository.Store, card *dto.ActionCard, now time.Time) (*agentmodel.WaitingCall, bool, error) {
	if card == nil {
		return nil, false, errors.New("缺少审批动作")
	}
	intent := card.Intent
	existing, found, err := tx.GetWaitingCallByRunCall(ctx, intent.RunID, intent.CallID)
	if err != nil {
		return nil, false, err
	}
	if found && existing != nil {
		if existing.Status != dto.WaitingCallStatusWaiting {
			return existing, false, nil
		}
		if existing.FormID == card.Approval.ID && existing.FormVersion == intent.Version {
			return existing, false, nil
		}
		moved, moveErr := tx.MoveApprovalWaitingCall(ctx, existing.ID, existing.FormID, existing.FormVersion, card.Approval.ID, intent.Version, intent.Tool, intent.Command, card.Approval.ExpiresAt, now)
		if moveErr != nil {
			return nil, false, moveErr
		}
		if !moved {
			return existing, false, nil
		}
		existing.FormID = card.Approval.ID
		existing.FormVersion = intent.Version
		existing.ToolName = intent.Tool
		existing.ArgumentsJSON = intent.Command
		existing.ExpiresAt = card.Approval.ExpiresAt
		existing.ResumeJSON = ""
		existing.ResumeEpoch = 0
		existing.InjectedAt = nil
		existing.InjectedSessionRevision = 0
		existing.ConsumedAt = nil
		existing.UpdatedAt = now
		return existing, false, nil
	}
	w := &agentmodel.WaitingCall{
		ID: uuid.NewString(), UserID: intent.UserID, ProjectID: intent.ProjectID, ConversationID: intent.ConversationID,
		Runtime: intent.Runtime, Kind: dto.WaitingCallKindApproval, RunID: intent.RunID, CallID: intent.CallID, ToolName: intent.Tool,
		FormID: card.Approval.ID, FormVersion: intent.Version, Status: dto.WaitingCallStatusWaiting,
		ArgumentsJSON: intent.Command, ExpiresAt: card.Approval.ExpiresAt, CreatedAt: now, UpdatedAt: now,
	}
	return w, true, nil
}

// stageApprovalWaiting 处理审批等待登记与调用 pending/指针同事务写入。
// API Run 返回 fenced 更新（含 waiting_call_id / state_json），Codex 仅登记等待供前端领取。
func (s *Service) stageApprovalWaiting(ctx context.Context, tx *repository.Store, run *dto.AgentRun, state *runState, emit func(string, any) error, card *dto.ActionCard, now time.Time) (map[string]any, *agentmodel.WaitingCall, error) {
	waiting, needsCreate, err := createOrMoveApprovalWaitingTx(ctx, tx, card, now)
	if err != nil || waiting == nil {
		return nil, waiting, err
	}
	if card.Intent.Runtime != "api" || run == nil {
		if needsCreate {
			if err := tx.CreateWaitingCall(ctx, waiting); err != nil {
				return nil, nil, err
			}
		}
		return nil, waiting, nil
	}
	if !needsCreate {
		// 阶段已存在（幂等重试/换报价已推进）：保持 pending，不重复建等待或重复发事件。
		return nil, waiting, nil
	}
	result := pendingToolResult(dto.ToolPendingWaitingApproval, "待用户确认，尚未执行", map[string]any{
		"waitingCallId": waiting.ID, "approvalId": card.Approval.ID, "intentId": card.Intent.ID,
		"formId": card.Approval.ID, "formVersion": card.Intent.Version, "version": card.Intent.Version, "kind": "approval",
	})
	updates, regErr := s.registerWaitingInTx(ctx, tx, run, state, emit, waiting, card.Intent.CallID, card.Intent.Tool, dto.ToolPendingWaitingApproval, "待用户确认，尚未执行", result, now)
	if regErr != nil {
		return nil, nil, regErr
	}
	return updates, waiting, nil
}

// stageApprovalWaitingCodex 在无 AgentRun 的 Codex/MCP 提案事务内登记等待调用（可复用阶段 CAS）。
func stageApprovalWaitingCodex(ctx context.Context, tx *repository.Store, card *dto.ActionCard, now time.Time) error {
	waiting, needsCreate, err := createOrMoveApprovalWaitingTx(ctx, tx, card, now)
	if err != nil || waiting == nil {
		return err
	}
	if needsCreate {
		if err := tx.CreateWaitingCall(ctx, waiting); err != nil {
			return err
		}
	}
	return nil
}

// finishApprovalWaiting 写入真实审批回执并唤醒原调用；只有等待阶段 CAS 赢家执行后续终态投影与通知。
func (s *Service) finishApprovalWaiting(ctx context.Context, card *dto.ActionCard, decision string, executed bool, outcome string, result map[string]any) {
	if card == nil {
		return
	}
	waiting, found, err := s.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Status != dto.WaitingCallStatusWaiting {
		return
	}
	now := time.Now().UTC()
	reason := card.Approval.Reason
	if reason == "" {
		if message, ok := result["message"].(string); ok && strings.TrimSpace(message) != "" {
			reason = message
		} else if outcome != "" {
			reason = outcome
		}
	}
	rejected := decision == "rejected" || decision == "expired" || decision == "invalidated" || decision == "cancelled"
	kind := agentwaiting.NormalizeKind(waiting)
	payload := dto.WorkResumePayload{
		WaitingCallID: waiting.ID, CallID: waiting.CallID, Tool: waiting.ToolName, Kind: kind,
		FormID: waiting.FormID, FormVersion: waiting.FormVersion, Rejected: rejected, Reason: reason,
		Approval: buildApprovalResumePayload(card, decision, executed, outcome, reason, result),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	// 已批准但结果未知/未执行（unconfirmed/ready）不写终态等待回执：保留 pending 待核对，由观察或恢复补写。
	if decision == "approved" && !executed {
		switch outcome {
		case "", "unconfirmed", "claimed", "ready", "waiting":
			return
		}
	}
	// 阶段 CAS：只有旧阶段仍 waiting 才能写入 ready；旧决定或换报价后迟到写入无操作返回。
	changed, err := s.store.MarkWaitingCallReady(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, string(raw), now)
	if err != nil || !changed {
		return
	}
	// 回执已保存：投影工具终态并尝试按当前指针+Run revision 转 queued（单赢家才通知）。
	s.projectApprovalWaiting(ctx, waiting, decision, executed, outcome, result, string(raw))
	if s.metrics != nil && s.metrics.AgentWaitings != nil {
		s.metrics.AgentWaitings.WithLabelValues("approval", decision).Inc()
	}
}

func buildApprovalResumePayload(card *dto.ActionCard, decision string, executed bool, outcome, reason string, result map[string]any) *dto.ApprovalResumePayload {
	payload := &dto.ApprovalResumePayload{
		ApprovalID: card.Approval.ID, IntentID: card.Intent.ID, Tool: card.Intent.Tool, Stage: card.Intent.Stage,
		Decision: decision, Executed: executed, Outcome: outcome, Reason: reason, Result: cloneResultMap(result),
	}
	if result != nil {
		payload.NodeID = kernel.FirstNonEmpty(stringValue(result["nodeId"]), stringValue(result["userTaskId"]))
		payload.TaskID = stringValue(result["taskId"])
		payload.ClientTaskID = stringValue(result["clientTaskId"])
		payload.MutationID = stringValue(result["mutationId"])
		if value, ok := result["revision"].(float64); ok {
			payload.Revision = int64(value)
		}
		payload.Billing = mapFromAny(result["billing"])
		payload.TaskFacts = mapFromAny(result["taskFacts"])
		payload.UserTaskID = stringValue(result["userTaskId"])
		if decided := stringValue(result["decision"]); decided != "" && payload.Decision == "" {
			payload.Decision = decided
		}
		if class := stringValue(result["errorClass"]); class != "" {
			payload.ErrorClass = class
		}
	}
	if payload.NodeID == "" {
		payload.NodeID = intentNodeID(card)
	}
	if payload.ClientTaskID == "" && card.Intent.Stage == "media" {
		var cmd payment.Command
		if json.Unmarshal([]byte(card.Intent.Command), &cmd) == nil {
			payload.ClientTaskID = cmd.Request.ClientTaskID
			if payload.NodeID == "" {
				payload.NodeID = cmd.Request.NodeID
			}
		}
	}
	if payload.ErrorClass == "" && result != nil {
		class := service.ClassifyToolResult(result)
		if class.Status == dto.ToolStatusFailed {
			payload.ErrorClass = class.ErrorClass
		}
	}
	return payload
}

func intentNodeID(card *dto.ActionCard) string {
	if card == nil {
		return ""
	}
	var cmd frozenCanvas
	if json.Unmarshal([]byte(card.Intent.Command), &cmd) == nil {
		if nodeID := stringValue(cmd.Result["nodeId"]); nodeID != "" {
			return nodeID
		}
	}
	return ""
}

// projectApprovalWaiting 在同一事务内把 pending 调用投影为确定终态，并通过多媒体等待屏障（Multi-Wait Barrier）汇聚：
//   - 若同一 Run 仍有其他 status=="waiting" 的未完成兄弟等待，仅推进 waiting_call_id 指向队首活跃等待并保持 waiting_* 停驻，绝不早醒；
//   - 仅当该 Run 下所有 WaitingCall 均已脱离 waiting 态且当前处于停驻态时，才发出 run_status(queued) 并唤醒 Pi。
func (s *Service) projectApprovalWaiting(ctx context.Context, waiting *agentmodel.WaitingCall, decision string, executed bool, outcome string, result map[string]any, resumeJSON string) {
	now := time.Now().UTC()
	run, found, err := s.store.GetRun(ctx, waiting.RunID)
	if waiting.Runtime != "api" || err != nil || !found || run == nil {
		// Codex/无 Run 行：只补写调用行真实回执（CAS 一次），不发 API 事件。
		if txErr := s.store.Transaction(ctx, func(tx *repository.Store) error {
			_, finalizeErr := s.finalizeWaitingToolCallTx(ctx, tx, waiting.RunID, waiting, resumeJSON, 0, nil, now)
			return finalizeErr
		}); txErr != nil {
			s.logger.Warn("finalize non-api waiting tool call failed", "waiting_call_id", waiting.ID, "run_id", waiting.RunID, "err", txErr)
		}
		return
	}
	if service.IsTerminalStatus(run.Status) {
		return
	}
	wake := false
	_, err = s.withFencedRunTx(ctx, waiting.RunID, "", 0, func(tx *repository.Store, dbRun *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		if _, err := s.finalizeWaitingToolCallTx(ctx, tx, waiting.RunID, waiting, resumeJSON, dbRun.LeaseEpoch, emit, now); err != nil {
			return nil, err
		}
		freshState, parseErr := parseRunState(dbRun.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		if tID := strings.TrimSpace(waiting.TaskID); tID != "" {
			removeActiveTaskIDs(freshState, []string{tID})
		}
		decision, decErr := s.waitingEng.DecideRunWakeUpTx(ctx, waitingStoreAdapter{Store: tx}, waiting.RunID, dbRun.Status, waiting.ID)
		if decErr != nil {
			return nil, decErr
		}
		freshState.WaitingCallID = decision.NextWaitingID
		if decision.ClearActiveList {
			freshState.ActiveTaskIDs = nil
		}
		if decision.ShouldWake {
			if err := emit(dto.EventRunStatus, dto.RunStatusPayload{Status: dto.RunStatusQueued, Revision: dbRun.Revision + 1}); err != nil {
				return nil, err
			}
			wake = true
			return map[string]any{
				"status":           dto.RunStatusQueued,
				"waiting_call_id":  decision.NextWaitingID,
				"active_task_id":   "",
				"lease_owner":      "",
				"lease_expires_at": nil,
				"state_json":       encodeRunState(freshState),
			}, nil
		}
		updates := map[string]any{
			"waiting_call_id": decision.NextWaitingID,
			"active_task_id":  decision.NextActiveTask,
			"state_json":      encodeRunState(freshState),
		}
		if decision.NextRunStatus != "" && decision.NextRunStatus != dbRun.Status {
			updates["status"] = decision.NextRunStatus
		}
		return updates, nil
	})
	if err != nil {
		if !errors.Is(err, ErrRunClosed) {
			s.logger.Warn("project approval waiting failed", "waiting_call_id", waiting.ID, "run_id", waiting.RunID, "err", err)
		}
		return
	}
	if wake {
		s.broker.Publish(waiting.RunID)
		s.scheduleResumeRun(waiting.RunID)
	}
}

// wakeWaitingRunIfNeeded 在恢复扫描中核验全部活跃等待均已完成后按 Revision CAS 补移交；终态 Run 永不重新调度。
func (s *Service) wakeWaitingRunIfNeeded(ctx context.Context, waiting *agentmodel.WaitingCall, now time.Time) bool {
	if waiting == nil || waiting.Runtime != "api" || (waiting.Status != dto.WaitingCallStatusReady && waiting.Status != dto.WaitingCallStatusResuming) {
		return false
	}
	run, found, err := s.store.GetRun(ctx, waiting.RunID)
	if err != nil || !found || run == nil || service.IsTerminalStatus(run.Status) {
		return false
	}
	if !isWaitingStatus(run.Status) {
		return false
	}
	woke := false
	_, err = s.withFencedRunTx(ctx, waiting.RunID, "", 0, func(tx *repository.Store, row *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		if !isWaitingStatus(row.Status) {
			return nil, errNoop
		}
		decision, decErr := s.waitingEng.DecideRunWakeUpTx(ctx, waitingStoreAdapter{Store: tx}, waiting.RunID, row.Status, row.WaitingCallID)
		if decErr != nil {
			return nil, decErr
		}
		if !decision.ShouldWake {
			return nil, errNoop
		}
		if err := emit(dto.EventRunStatus, dto.RunStatusPayload{Status: dto.RunStatusQueued, Revision: row.Revision + 1}); err != nil {
			return nil, err
		}
		woke = true
		updates := map[string]any{
			"status":           dto.RunStatusQueued,
			"waiting_call_id":  decision.NextWaitingID,
			"active_task_id":   "",
			"lease_owner":      "",
			"lease_expires_at": nil,
		}
		if freshState, parseErr := parseRunState(row.StateJSON); parseErr == nil && freshState != nil {
			freshState.WaitingCallID = decision.NextWaitingID
			if decision.ClearActiveList {
				freshState.ActiveTaskIDs = nil
			}
			updates["state_json"] = encodeRunState(freshState)
		}
		return updates, nil
	})
	if errors.Is(err, errNoop) || err != nil {
		return false
	}
	if woke {
		s.broker.Publish(waiting.RunID)
		s.scheduleResumeRun(waiting.RunID)
	}
	return woke
}

// attachAPIWaitingToRunTx 供表单登记事务复用：锁行强校验不可变 RunLeaseFence（含租约有效期），
// 同事务以 fence.LeaseEpoch 写调用 pending、Run 指针、事件并确认旧恢复。
// 返回值是需要在最外层事务提交后唤醒的 Run ID，禁止在事务内直接广播。
func (s *Service) attachAPIWaitingToRunTx(ctx context.Context, tx *repository.Store, fence dto.RunLeaseFence, waiting *agentmodel.WaitingCall, callID, toolName, pendingCode string, result map[string]any, now time.Time) (string, error) {
	if waiting == nil || waiting.Runtime != "api" {
		return "", nil
	}
	if !fence.Valid() || fence.RunID != waiting.RunID {
		return "", ErrStaleLease
	}
	if err := tx.LockRunForEvents(ctx, waiting.RunID); err != nil {
		return "", err
	}
	run, found, err := tx.GetRun(ctx, waiting.RunID)
	if err != nil {
		return "", err
	}
	if !found || run == nil || !service.IsActiveStatus(run.Status) {
		return "", ErrRunClosed
	}
	if run.LeaseOwner != fence.LeaseOwner || run.LeaseEpoch != fence.LeaseEpoch {
		return "", ErrStaleLease
	}
	if run.LeaseExpiresAt != nil && !run.LeaseExpiresAt.After(now) {
		return "", ErrStaleLease
	}
	state, err := parseRunState(run.StateJSON)
	if err != nil {
		return "", err
	}
	seq, err := tx.NextEventSequence(ctx, waiting.RunID)
	if err != nil {
		return "", err
	}
	emit := func(kind string, payload any) error {
		event := &dto.AgentRunEvent{
			RunID: waiting.RunID, Sequence: seq, Kind: service.NormalizeEventKind(kind),
			PayloadJSON: marshalEventPayload(kind, payload), CreatedAt: now,
		}
		if err := tx.AppendEvent(ctx, event); err != nil {
			return err
		}
		seq++
		return nil
	}
	updates, err := s.settlePreviousResumeTx(ctx, tx, run, state, emit, now)
	if err != nil {
		return "", err
	}
	if result == nil {
		result = pendingToolResult(pendingCode, "等待用户输入", map[string]any{
			"waitingCallId": waiting.ID, "formId": waiting.FormID, "formVersion": waiting.FormVersion, "kind": "form",
		})
	}
	payload := dto.ToolPendingPayload{
		CallID: callID, Name: toolName, Code: pendingCode, Summary: "等待用户输入",
		WaitingCallID: waiting.ID, FormID: waiting.FormID, FormVersion: waiting.FormVersion, Kind: "form",
	}
	if _, err := s.markToolPendingTx(ctx, tx, waiting.RunID, callID, toolName, fence.LeaseEpoch, payload, result, emit); err != nil {
		return "", err
	}
	if err := emit(dto.EventWaitingCall, waitingCallEventPayload(waiting)); err != nil {
		return "", err
	}
	state.WaitingCallID = waiting.ID
	updates["waiting_call_id"] = waiting.ID
	updates["state_json"] = encodeRunState(state)
	updates["updated_at"] = now
	updates["revision"] = run.Revision + 1
	ok, err := tx.UpdateRunFenced(ctx, run.ID, run.Revision, fence.LeaseOwner, fence.LeaseEpoch, updates)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrStaleLease
	}
	return run.ID, nil
}

func isWaitingStatus(status string) bool {
	return service.IsWaitingStatus(status)
}

// observeCanvasAction 在审批执行后失联时核对原动作键：已应用直接读回结果；未应用则仅在目标字段基线
// 仍成立时用同一动作键补执行；任何目标冲突交由调用方保留待核对，不重新生成授权。
func (s *Service) observeCanvasAction(ctx context.Context, card *dto.ActionCard, p dto.CanvasProjectSnapshot) (map[string]any, error) {
	i := card.Intent
	var command frozenCanvas
	if json.Unmarshal([]byte(i.Command), &command) != nil || len(command.Operations) == 0 {
		return nil, kernel.BadRequest("操作损坏")
	}
	if service.CanvasOperationsApplied(command.Operations, p.Nodes, p.Connections) {
		result := cloneObjectMap(command.Result)
		result["state"] = "completed"
		result["revision"] = p.Revision
		result["mutationId"] = i.ActionKey
		return result, nil
	}
	if err := service.ValidateCanvasOperations(command.Operations, p.Nodes, p.Connections); err != nil {
		return nil, kernel.BadRequest(err.Error())
	}
	if err := applyFrozenAnchorCardSync(ctx, s.ports.Execution.AnchorCards, command.AnchorCardSync, true); err != nil {
		return nil, err
	}
	snapRes, err := s.ports.Workspace.Canvas.ApplyOperationsWithSnapshot(ctx, i.UserID, i.ProjectID, i.ActionKey, p.Revision, command.Operations)
	if err != nil {
		return nil, err
	}
	result := cloneObjectMap(command.Result)
	result["state"] = "completed"
	if command.RenameTo != "" {
		if renameErr := s.ports.Workspace.Canvas.RenameProject(ctx, i.UserID, i.ProjectID, command.RenameTo); renameErr == nil {
			result["projectTitle"] = command.RenameTo
			if fresh, freshErr := s.ports.Workspace.Canvas.GetProject(ctx, i.UserID, i.ProjectID); freshErr == nil {
				if h := snapshotHashOfProject(fresh); canvascap.IsValidSnapshotHash(h) {
					snapRes.AfterSnapshotHash = h
				}
				if fresh.Revision > snapRes.Revision {
					snapRes.Revision = fresh.Revision
				}
			}
		}
	}
	result["revision"] = snapRes.Revision
	result["mutationId"] = snapRes.MutationID
	if rec, mutErr := s.recordCanvasMutation(ctx, i, snapRes, result); mutErr == nil && rec != nil {
		result["undo"] = rec
		result["undoStatus"] = agentmodel.CanvasMutationStatusApplied
	}
	return result, nil
}

// persistCanvasObservation 把真实画布回执、调用行终态和事件在同一事务投影，不再直接覆写结果。
func (s *Service) persistCanvasObservation(ctx context.Context, card *dto.ActionCard, result map[string]any) error {
	raw, _ := json.Marshal(result)
	i := card.Intent
	now := time.Now().UTC()
	if i.Runtime != "api" {
		return s.store.Transaction(ctx, func(tx *repository.Store) error {
			if err := tx.FinishAction(ctx, card.Attempt.ID, "completed", string(raw)); err != nil {
				return err
			}
			waiting, found, err := tx.GetWaitingCallByApproval(ctx, card.Approval.ID)
			if err != nil || !found || waiting == nil {
				return err
			}
			payload := dto.WorkResumePayload{
				WaitingCallID: waiting.ID, CallID: waiting.CallID, Tool: waiting.ToolName, Kind: "approval",
				FormID: waiting.FormID, FormVersion: waiting.FormVersion,
				Approval: buildApprovalResumePayload(card, "approved", true, "completed", "", result),
			}
			resumeRaw, _ := json.Marshal(payload)
			if waiting.Status == dto.WaitingCallStatusWaiting {
				_, err = tx.MarkWaitingCallReady(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, string(resumeRaw), now)
			} else if waiting.Status == dto.WaitingCallStatusReady {
				_, err = tx.UpdateWaitingCallResume(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, string(resumeRaw), now)
			}
			if err != nil {
				return err
			}
			_, err = s.finalizeWaitingToolCallTx(ctx, tx, waiting.RunID, waiting, string(resumeRaw), 0, nil, now)
			return err
		})
	}
	run, found, err := s.store.GetRun(ctx, i.RunID)
	if err != nil {
		return err
	}
	waiting, waitFound, err := s.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil {
		return err
	}
	var resumeRaw string
	if waitFound && waiting != nil {
		payload := dto.WorkResumePayload{
			WaitingCallID: waiting.ID, CallID: waiting.CallID, Tool: waiting.ToolName, Kind: "approval",
			FormID: waiting.FormID, FormVersion: waiting.FormVersion,
			Approval: buildApprovalResumePayload(card, "approved", true, "completed", "", result),
		}
		encoded, _ := json.Marshal(payload)
		resumeRaw = string(encoded)
	}
	if found && run != nil && !service.IsTerminalStatus(run.Status) {
		wake := false
		_, txErr := s.withFencedRunTx(ctx, i.RunID, "", 0, func(tx *repository.Store, dbRun *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			if err := tx.FinishAction(ctx, card.Attempt.ID, "completed", string(raw)); err != nil {
				return nil, err
			}
			if waitFound && waiting != nil {
				if waiting.Status == dto.WaitingCallStatusWaiting {
					_, err := tx.MarkWaitingCallReady(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, resumeRaw, now)
					if err != nil {
						return nil, err
					}
				} else if waiting.Status == dto.WaitingCallStatusReady {
					_, err := tx.UpdateWaitingCallResume(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, resumeRaw, now)
					if err != nil {
						return nil, err
					}
				}
				if _, err := s.finalizeWaitingToolCallTx(ctx, tx, dbRun.ID, waiting, resumeRaw, dbRun.LeaseEpoch, emit, now); err != nil {
					return nil, err
				}
				decision, decErr := s.waitingEng.DecideRunWakeUpTx(ctx, waitingStoreAdapter{Store: tx}, dbRun.ID, dbRun.Status, waiting.ID)
				if decErr != nil {
					return nil, decErr
				}
				updates := map[string]any{
					"waiting_call_id": decision.NextWaitingID,
					"active_task_id":  decision.NextActiveTask,
				}
				if freshState, parseErr := parseRunState(dbRun.StateJSON); parseErr == nil && freshState != nil {
					freshState.WaitingCallID = decision.NextWaitingID
					if decision.ClearActiveList {
						freshState.ActiveTaskIDs = nil
					}
					updates["state_json"] = encodeRunState(freshState)
				}
				if decision.ShouldWake {
					if err := emit(dto.EventRunStatus, dto.RunStatusPayload{Status: dto.RunStatusQueued, Revision: dbRun.Revision + 1}); err != nil {
						return nil, err
					}
					wake = true
					updates["status"] = dto.RunStatusQueued
					updates["lease_owner"] = ""
					updates["lease_expires_at"] = nil
				} else if decision.NextRunStatus != "" && decision.NextRunStatus != dbRun.Status {
					updates["status"] = decision.NextRunStatus
				}
				return updates, nil
			}
			return map[string]any{}, nil
		})
		if txErr != nil && !errors.Is(txErr, ErrRunClosed) {
			return txErr
		}
		if wake {
			s.broker.Publish(i.RunID)
			s.scheduleResumeRun(i.RunID)
		}
		return nil
	}
	return s.store.Transaction(ctx, func(tx *repository.Store) error {
		if err := tx.FinishAction(ctx, card.Attempt.ID, "completed", string(raw)); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if waitFound && waiting != nil {
			if _, finalizeErr := s.finalizeWaitingToolCallTx(ctx, tx, waiting.RunID, waiting, resumeRaw, 0, nil, now); finalizeErr != nil {
				return finalizeErr
			}
		}
		return nil
	})
}

var errNoop = errors.New("noop")

// updateWaitingStagePending 在阶段推进（草稿→付款/换报价）时只更新调用 pending 结果，不产生终态。
func (s *Service) updateWaitingStagePending(ctx context.Context, runID string, next *dto.ActionCard, now time.Time) {
	if runID == "" || next == nil {
		return
	}
	run, found, err := s.store.GetRun(ctx, runID)
	if err != nil || !found || run == nil || service.IsTerminalStatus(run.Status) {
		return
	}
	waiting, hasWaiting, err := s.store.GetWaitingCallByApproval(ctx, next.Approval.ID)
	if err != nil || !hasWaiting || waiting == nil || waiting.Status != dto.WaitingCallStatusWaiting {
		return
	}
	_, err = s.withFencedRunTx(ctx, runID, "", 0, func(tx *repository.Store, dbRun *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		result := pendingToolResult(dto.ToolPendingWaitingApproval, "待用户确认，尚未执行", map[string]any{
			"waitingCallId": waiting.ID, "approvalId": next.Approval.ID, "intentId": next.Intent.ID,
			"formId": next.Approval.ID, "formVersion": next.Intent.Version, "version": next.Intent.Version, "kind": "approval",
		})
		updated, updateErr := tx.UpdateToolCallPending(ctx, runID, next.Intent.CallID, waiting.ID, service.EncodeToolResult(result), dbRun.LeaseEpoch)
		if updateErr != nil {
			return nil, updateErr
		}
		if !updated {
			return nil, errNoop
		}
		payload := dto.ToolPendingPayload{
			CallID: next.Intent.CallID, Name: next.Intent.Tool, Code: dto.ToolPendingWaitingApproval,
			Summary: "待用户确认，尚未执行", WaitingCallID: waiting.ID, ApprovalID: next.Approval.ID,
			IntentID: next.Intent.ID, FormID: next.Approval.ID, FormVersion: next.Intent.Version, Kind: "approval",
		}
		if err := emit(dto.EventToolPending, payload); err != nil {
			return nil, err
		}
		if err := emit(dto.EventWaitingCall, waitingCallEventPayload(waiting)); err != nil {
			return nil, err
		}
		state, parseErr := parseRunState(dbRun.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		state.WaitingCallID = waiting.ID
		return map[string]any{"waiting_call_id": waiting.ID, "state_json": encodeRunState(state)}, nil
	})
	if err != nil && !errors.Is(err, errNoop) && !errors.Is(err, ErrRunClosed) {
		s.logger.Warn("update waiting stage pending failed", "run_id", runID, "err", err)
	}
}

// updateToolPendingReview 把结果未知的调用更新为待核对非终态（不标失败/未执行）；
// Bridge 调用路径传入不可变 fence（owner/epoch），审批异步路径传空 owner。
func (s *Service) updateToolPendingReview(ctx context.Context, runID, owner string, epoch int64, callID, waitingID, name string, result map[string]any, now time.Time) error {
	if runID == "" || callID == "" {
		return nil
	}
	run, found, err := s.store.GetRun(ctx, runID)
	if err != nil || !found || run == nil || service.IsTerminalStatus(run.Status) {
		return nil
	}
	if result == nil {
		result = pendingToolResult(dto.ToolPendingNeedsReview, "执行结果待核对", map[string]any{"waitingCallId": waitingID})
	}
	_, err = s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, dbRun *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		callEpoch := epoch
		if owner == "" {
			callEpoch = dbRun.LeaseEpoch
		}
		updated, updateErr := tx.UpdateToolCallPending(ctx, runID, callID, waitingID, service.EncodeToolResult(result), callEpoch)
		if updateErr != nil || !updated {
			return nil, updateErr
		}
		payload := dto.ToolPendingPayload{
			CallID: callID, Name: name, Code: dto.ToolPendingNeedsReview, Summary: stringValue(result["message"]),
			WaitingCallID: waitingID, ApprovalID: stringValue(result["approvalId"]),
		}
		return map[string]any{}, emit(dto.EventToolPending, payload)
	})
	if err != nil {
		if errors.Is(err, ErrStaleLease) {
			return err
		}
		if !errors.Is(err, ErrRunClosed) {
			s.logger.Warn("update tool pending review failed", "run_id", runID, "call_id", callID, "err", err)
		}
	}
	return nil
}

func (s *Service) emitCanvasChangedEvent(ctx context.Context, runID, owner string, epoch int64, payload dto.CanvasChangedPayload) error {
	if runID == "" || payload.Revision <= 0 {
		return nil
	}
	run, found, err := s.store.GetRun(ctx, runID)
	if err != nil || !found || run == nil || service.IsTerminalStatus(run.Status) {
		return nil
	}
	if payload.ProjectID == "" && run != nil {
		payload.ProjectID = run.ProjectID
	}
	if payload.Source == "" {
		payload.Source = "agent"
	}
	_, err = s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, dbRun *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		return map[string]any{}, emit(dto.EventCanvasChanged, payload)
	})
	if err != nil {
		if errors.Is(err, ErrStaleLease) {
			return err
		}
		if !errors.Is(err, ErrRunClosed) {
			s.logger.Warn("emit canvas_changed failed", "run_id", runID, "err", err)
		}
	}
	return nil
}
