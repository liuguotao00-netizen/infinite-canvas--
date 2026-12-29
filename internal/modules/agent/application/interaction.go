package application

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	agentwaiting "mfncanvas/internal/modules/agent/application/waiting"
	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// workMeta 记录表单提案的等待调用归属；API 模式必须携带不可变 RunLeaseFence 防止失租越权写入。
type workMeta struct {
	runtime string
	runID   string
	callID  string
	fence   dto.RunLeaseFence
}

func platformRunKey(user, project, conversation, execution string) string {
	raw, _ := json.Marshal([]string{user, project, conversation, execution})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func findConfirmation(confirmations []dto.WorkConfirmation, fingerprint string) (dto.WorkConfirmation, bool) {
	if fingerprint == "" {
		return dto.WorkConfirmation{}, false
	}
	for _, item := range confirmations {
		if item.Fingerprint == fingerprint {
			return item, true
		}
	}
	return dto.WorkConfirmation{}, false
}

func upsertConfirmation(out *dto.WorkSnapshot, item dto.WorkConfirmation) {
	for n := range out.Confirmations {
		if out.Confirmations[n].Fingerprint == item.Fingerprint && out.Confirmations[n].FormID == item.FormID {
			out.Confirmations[n] = item
			return
		}
	}
	out.Confirmations = append(out.Confirmations, item)
	if len(out.Confirmations) > 32 {
		out.Confirmations = out.Confirmations[len(out.Confirmations)-32:]
	}
}

// settleExpiredForm 在写事务中把已过期表单记入确认点账本；相同确认点不会再次自动追问。
func settleExpiredForm(out *dto.WorkSnapshot, now time.Time) bool {
	if out.Form == nil || out.Form.State != "waiting_input" || now.Before(out.Form.Expires) {
		return false
	}
	out.Form.State = "expired"
	if out.Form.Fingerprint == "" {
		out.Form.Fingerprint = service.ConfirmationFingerprint(out.Form.Fields)
	}
	upsertConfirmation(out, dto.WorkConfirmation{
		Key: out.Form.ID, Fingerprint: out.Form.Fingerprint, FormID: out.Form.ID,
		State: "expired", Reason: "表单已过期", At: out.Form.Expires,
	})
	return true
}

// resolveWaitingCallAnswer 在同一事务里消费等待表单并唤醒原 API Run；不重跑原提示、不新建任务。
// 等待调用不存在、状态不符或条件更新失败必须返回冲突，不能留下已回答表单的半状态。
func resolveWaitingCallAnswer(ctx context.Context, tx *repository.Store, wc *agentmodel.WaitingCall, d dto.WorkRequest, workVersion int64, now time.Time) (string, error) {
	conflict := kernel.NewBusinessError("idempotency_key_conflict", "等待交互已变化，请刷新")
	if wc == nil || wc.Status != dto.WaitingCallStatusWaiting || wc.ToolName != "present_choices" || wc.FormID != d.FormID || wc.FormVersion != d.FormVersion || !now.Before(wc.ExpiresAt) {
		return "", conflict
	}
	payload := dto.WorkResumePayload{
		WaitingCallID: wc.ID, CallID: wc.CallID, Tool: wc.ToolName, Kind: "form",
		FormID: wc.FormID, FormVersion: wc.FormVersion, WorkVersion: workVersion,
		Rejected: d.Reject, Reason: strings.TrimSpace(d.Reason),
	}
	if !d.Reject {
		payload.Answers = d.Answers
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var run *dto.AgentRun
	if wc.Runtime == "api" {
		// 与取消/过期扫描保持同一锁序：先锁 Run 再 CAS 等待行，避免 Postgres 相反时序死锁。
		if err := tx.LockRunForEvents(ctx, wc.RunID); err != nil {
			return "", err
		}
		loaded, found, loadErr := tx.GetRun(ctx, wc.RunID)
		if loadErr != nil {
			return "", loadErr
		}
		if !found || loaded == nil || service.IsTerminalStatus(loaded.Status) || loaded.WaitingCallID != wc.ID {
			return "", conflict
		}
		run = loaded
	}
	changed, err := tx.MarkWaitingCallReady(ctx, wc.ID, wc.FormID, wc.FormVersion, string(raw), now)
	if err != nil {
		return "", err
	}
	if !changed {
		return "", conflict
	}
	if wc.Runtime != "api" {
		return "", nil
	}
	// 只有当前阻塞指针匹配且 Run 仍停驻等待输入时，才以 Revision CAS 转 queued；旧等待不能唤醒新审批。
	if run.Status == dto.RunStatusWaitingInput {
		updates := map[string]any{
			"status": dto.RunStatusQueued, "lease_owner": "", "lease_expires_at": nil,
			"waiting_call_id": wc.ID, "updated_at": now, "revision": run.Revision + 1,
		}
		ok, err := tx.UpdateRunCAS(ctx, run.ID, run.Revision, updates)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", kernel.NewBusinessError("idempotency_key_conflict", "Run 状态已变化，请刷新")
		}
		seq, err := tx.NextEventSequence(ctx, run.ID)
		if err != nil {
			return "", err
		}
		event := &dto.AgentRunEvent{
			RunID: run.ID, Sequence: seq, Kind: dto.EventRunStatus,
			PayloadJSON: marshalEventPayload(dto.EventRunStatus, dto.RunStatusPayload{Status: dto.RunStatusQueued, Revision: run.Revision + 1}),
			CreatedAt:   now,
		}
		if err := tx.AppendEvent(ctx, event); err != nil {
			return "", err
		}
		return run.ID, nil
	}
	return "", nil
}

// attachWaiting 默认只消费活动等待（waiting/ready/resuming）；恢复接口可在 includeResume 时附带刚完成的回执。
func attachWaiting(out *dto.WorkSnapshot, waiting []agentmodel.WaitingCall, includeResume bool) {
	out.Waiting = nil
	for i := range waiting {
		w := waiting[i]
		active := w.Status == dto.WaitingCallStatusWaiting || w.Status == dto.WaitingCallStatusReady || w.Status == dto.WaitingCallStatusResuming
		if !active && !(includeResume && w.Status == dto.WaitingCallStatusResumed) {
			continue
		}
		out.Waiting = &dto.WorkWaitingView{
			ID: w.ID, Runtime: w.Runtime, Kind: agentwaiting.NormalizeKind(&w), RunID: w.RunID, CallID: w.CallID, Tool: w.ToolName,
			FormID: w.FormID, FormVersion: w.FormVersion, TaskID: w.TaskID, BatchID: w.BatchID, Status: w.Status,
			CanResume:   w.Status == dto.WaitingCallStatusReady || w.Status == dto.WaitingCallStatusResuming,
			ResumeEpoch: w.ResumeEpoch, UpdatedAt: w.UpdatedAt,
		}
		if includeResume && (w.Status == dto.WaitingCallStatusReady || w.Status == dto.WaitingCallStatusResuming) && w.ResumeJSON != "" {
			var payload dto.WorkResumePayload
			if json.Unmarshal([]byte(w.ResumeJSON), &payload) == nil {
				out.Waiting.Resume = &payload
			}
		}
		return
	}
}
