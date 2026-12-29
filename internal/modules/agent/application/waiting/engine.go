package waiting

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// RegisterMediaWaitInput 描述直接登记一条 media / media_batch 阻塞等待所需的参数。
type RegisterMediaWaitInput struct {
	UserID         string
	ProjectID      string
	ConversationID string
	Runtime        string
	Kind           string
	RunID          string
	CallID         string
	ToolName       string
	FormID         string
	FormVersion    int64
	TaskID         string
	BatchID        string
	ArgumentsJSON  string
	ExpiresAt      time.Time
	Now            time.Time
}

// NormalizeKind 返回 WaitingCall 的一等等待类别（form|approval|media|media_batch），
// 禁止用工具名或表单前缀猜测等待语义；仅空字段兜底为 form。
func NormalizeKind(w *agentmodel.WaitingCall) string {
	if w == nil {
		return agentdto.WaitingCallKindForm
	}
	switch strings.TrimSpace(w.Kind) {
	case agentdto.WaitingCallKindForm,
		agentdto.WaitingCallKindApproval,
		agentdto.WaitingCallKindMedia,
		agentdto.WaitingCallKindMediaBatch:
		return strings.TrimSpace(w.Kind)
	default:
		return agentdto.WaitingCallKindForm
	}
}

// RunStatusForWaiting 按一等字段 w.Kind 推导对应的 Run 停驻状态。
func RunStatusForWaiting(w *agentmodel.WaitingCall) string {
	switch NormalizeKind(w) {
	case agentdto.WaitingCallKindApproval:
		return agentdto.RunStatusWaitingApproval
	case agentdto.WaitingCallKindMedia, agentdto.WaitingCallKindMediaBatch:
		return agentdto.RunStatusWaitingMedia
	default:
		return agentdto.RunStatusWaitingInput
	}
}

// RegisterMediaWait 为异步媒体生成或批量并发媒体登记 media/media_batch 阻塞等待。
// 同一 (runID, callID) 幂等返回已有等待行，不重复创建。
func (e *Engine) RegisterMediaWait(ctx context.Context, input RegisterMediaWaitInput) (*agentmodel.WaitingCall, error) {
	return e.RegisterMediaWaitTx(ctx, e.store, input)
}

// RegisterMediaWaitTx 在调用方事务（或默认 Store）内登记 media/media_batch 阻塞等待，
// 统一 FormID 规则（优先使用显式 FormID；缺省时 batch 生成 batch-<batchID>:<callID> 防多轮 continue/retry 碰撞唯一索引，单媒生成 media-<id>）。
func (e *Engine) RegisterMediaWaitTx(ctx context.Context, store Store, input RegisterMediaWaitInput) (*agentmodel.WaitingCall, error) {
	if store == nil {
		store = e.store
	}
	kind := strings.TrimSpace(input.Kind)
	if kind != agentdto.WaitingCallKindMedia && kind != agentdto.WaitingCallKindMediaBatch {
		return nil, errors.New("仅允许登记 media 或 media_batch 类型的等待")
	}
	runID := strings.TrimSpace(input.RunID)
	callID := strings.TrimSpace(input.CallID)
	if runID == "" || callID == "" {
		return nil, errors.New("缺少 runId 或 callId")
	}
	existing, found, err := store.GetWaitingCallByRunCall(ctx, runID, callID)
	if err != nil {
		return nil, err
	}
	if found && existing != nil {
		return existing, nil
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	expiresAt := input.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = now.Add(e.defaultMediaTTL)
	}
	id := "wait-" + uuid.NewString()
	formID := strings.TrimSpace(input.FormID)
	if formID == "" {
		if kind == agentdto.WaitingCallKindMediaBatch && strings.TrimSpace(input.BatchID) != "" {
			formID = "batch-" + strings.TrimSpace(input.BatchID) + ":" + callID
		} else {
			formID = "media-" + id
		}
	}
	formVersion := input.FormVersion
	if formVersion <= 0 {
		formVersion = 1
	}
	runtimeName := strings.TrimSpace(input.Runtime)
	if runtimeName == "" {
		runtimeName = "api"
	}
	w := &agentmodel.WaitingCall{
		ID:             id,
		UserID:         strings.TrimSpace(input.UserID),
		ProjectID:      strings.TrimSpace(input.ProjectID),
		ConversationID: strings.TrimSpace(input.ConversationID),
		Runtime:        runtimeName,
		Kind:           kind,
		RunID:          runID,
		CallID:         callID,
		ToolName:       strings.TrimSpace(input.ToolName),
		FormID:         formID,
		FormVersion:    formVersion,
		TaskID:         strings.TrimSpace(input.TaskID),
		BatchID:        strings.TrimSpace(input.BatchID),
		Status:         agentdto.WaitingCallStatusWaiting,
		ArgumentsJSON:  input.ArgumentsJSON,
		ExpiresAt:      expiresAt,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := store.CreateWaitingCall(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// PromoteApprovalToMediaWait 在审批批准并成功提交异步媒体（或启动批次）后，
// 原位将 approval 等待晋升为 media / media_batch 阻塞态，复用原 waiting_call.id 并 CAS 校验阶段。
func (e *Engine) PromoteApprovalToMediaWait(ctx context.Context, approvalID, kind, taskID, batchID string, expiresAt, now time.Time) (*agentmodel.WaitingCall, bool, error) {
	return e.PromoteApprovalToMediaWaitTx(ctx, e.store, approvalID, kind, taskID, batchID, expiresAt, now)
}

// PromoteApprovalToMediaWaitTx 在调用方事务（或默认 Store）内将 approval 等待原位晋升为 media / media_batch 阻塞态。
func (e *Engine) PromoteApprovalToMediaWaitTx(ctx context.Context, store Store, approvalID, kind, taskID, batchID string, expiresAt, now time.Time) (*agentmodel.WaitingCall, bool, error) {
	if store == nil {
		store = e.store
	}
	kind = strings.TrimSpace(kind)
	if kind != agentdto.WaitingCallKindMedia && kind != agentdto.WaitingCallKindMediaBatch {
		return nil, false, errors.New("仅允许晋升为 media 或 media_batch 等待类型")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if expiresAt.IsZero() {
		expiresAt = now.Add(e.defaultMediaTTL)
	}
	w, found, err := store.GetWaitingCallByApproval(ctx, strings.TrimSpace(approvalID))
	if err != nil || !found || w == nil {
		return nil, false, err
	}
	if w.Status != agentdto.WaitingCallStatusWaiting || NormalizeKind(w) != agentdto.WaitingCallKindApproval {
		return w, false, nil
	}
	promoted, err := store.PromoteApprovalWaitingToMediaTx(ctx, w.ID, w.FormID, w.FormVersion, kind, strings.TrimSpace(taskID), strings.TrimSpace(batchID), expiresAt, now)
	if err != nil || !promoted {
		return w, false, err
	}
	w.Kind = kind
	w.TaskID = strings.TrimSpace(taskID)
	w.BatchID = strings.TrimSpace(batchID)
	w.ExpiresAt = expiresAt
	w.UpdatedAt = now
	return w, true, nil
}

// DeliveryApprovalOutcome 按真实持久化回执生成审批恢复结果：
// 严格硬切语义——绝不把 inProgress: true 或 running 状态伪装成 executed=true，
// 避免模型误以为异步媒体已经生成完毕。
func DeliveryApprovalOutcome(card *agentdto.ActionCard) (executed bool, outcome string, delivery map[string]any) {
	delivery = map[string]any{}
	if card != nil && strings.TrimSpace(card.Attempt.Receipt) != "" {
		_ = json.Unmarshal([]byte(card.Attempt.Receipt), &delivery)
	}
	state := ""
	if card != nil {
		state = strings.TrimSpace(card.Attempt.State)
	}
	if len(delivery) == 0 {
		delivery["state"] = state
	}
	inProgress, _ := delivery["inProgress"].(bool)
	if inProgress || state == agentdto.AttemptStateRunning {
		if _, exists := delivery["message"]; !exists {
			delivery["message"] = "生成任务已提交，正在运行"
		}
		return false, agentdto.AttemptStateRunning, delivery
	}
	if state == agentdto.AttemptStateCompleted {
		return true, agentdto.AttemptStateCompleted, delivery
	}
	return false, state, delivery
}

// ExpireDueWaitingCalls 是唯一过期等待分页扫描入口，按 (expires_at, id) 游标推进直到清空窗口或达页上限。
func (e *Engine) ExpireDueWaitingCalls(ctx context.Context, now time.Time) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var afterExpiresAt time.Time
	afterID := ""
	for page := 0; page < ScanMaxPages; page++ {
		if ctx.Err() != nil {
			return
		}
		rows, err := e.store.ExpiredWaitingCalls(ctx, now, afterExpiresAt, afterID, ScanLimit)
		if err != nil {
			if e.hooks.OnScanError != nil {
				e.hooks.OnScanError()
			}
			return
		}
		if len(rows) == 0 {
			return
		}
		for i := range rows {
			if ctx.Err() != nil {
				return
			}
			w := rows[i]
			e.ExpireWaitingCall(ctx, &w, now)
			afterExpiresAt, afterID = w.ExpiresAt, w.ID
		}
		if len(rows) < ScanLimit {
			return
		}
	}
}

// approvalHeldForExpiry 在过期事务内仅关闭仍为 pending 的审批（actor="system"）；
// 已被合法批准或与人工决定 CAS 竞争失败时返回 held=true，交由执行/观察路径收尾，不得强行过期。
func (e *Engine) approvalHeldForExpiry(ctx context.Context, tx Store, w *agentmodel.WaitingCall, now time.Time) (bool, error) {
	if w == nil || NormalizeKind(w) != agentdto.WaitingCallKindApproval {
		return false, nil
	}
	cards, err := tx.ActionCards(ctx, w.UserID, w.ProjectID, w.ConversationID, w.FormID)
	if err != nil {
		return false, err
	}
	if len(cards) != 1 {
		return false, nil
	}
	card := cards[0]
	switch card.Approval.State {
	case "approved":
		return true, nil
	case "pending":
		expired, expireErr := tx.ExpirePendingApprovalTx(ctx, card.Approval.ID, card.Intent.ID, "waiting_timeout", now)
		if expireErr != nil {
			return false, expireErr
		}
		if !expired {
			return true, nil
		}
	}
	return false, nil
}

// ExpireWaitingCall 是单条等待记录的唯一过期收口：
//   - 事务内统一按锁序先锁 Run 再 CAS 审批（actor="system"）与等待行；
//   - 仅关闭过期等待与 pending 审批、取消对应等待中的 Run 并投影 tool_deferred；
//   - 严禁调用 CancelTask（不中止已提交的上游媒体任务），绝不唤醒 LLM。
func (e *Engine) ExpireWaitingCall(ctx context.Context, w *agentmodel.WaitingCall, now time.Time) {
	if w == nil || strings.TrimSpace(w.ID) == "" {
		return
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	code, message, deferredCode := expiryCodesForWaiting(w)
	expiredRow := false
	hadEvents := false

	err := e.store.Transaction(ctx, func(tx Store) error {
		if w.Runtime != "api" || strings.TrimSpace(w.RunID) == "" {
			held, approvalErr := e.approvalHeldForExpiry(ctx, tx, w, now)
			if approvalErr != nil || held {
				return approvalErr
			}
			changed, expireErr := tx.ExpireWaitingCall(ctx, w.ID, w.FormID, w.FormVersion, "waiting_timeout", now)
			if expireErr != nil || !changed {
				return expireErr
			}
			expiredRow = true
			return tx.ProjectWaitingDeferredTx(ctx, w.RunID, w, deferredCode, message, now)
		}
		// 与回答/取消保持同一锁序：先锁 Run 再 CAS 审批与等待行。
		if lockErr := tx.LockRunForEvents(ctx, w.RunID); lockErr != nil {
			return lockErr
		}
		run, found, loadErr := tx.GetRun(ctx, w.RunID)
		if loadErr != nil {
			return loadErr
		}
		held, approvalErr := e.approvalHeldForExpiry(ctx, tx, w, now)
		if approvalErr != nil || held {
			return approvalErr
		}
		changed, expireErr := tx.ExpireWaitingCall(ctx, w.ID, w.FormID, w.FormVersion, "waiting_timeout", now)
		if expireErr != nil || !changed {
			return expireErr
		}
		expiredRow = true
		w.Status = agentdto.WaitingCallStatusExpired
		if !found || run == nil || agentservice.IsTerminalStatus(run.Status) || run.WaitingCallID != w.ID {
			return tx.ProjectWaitingDeferredTx(ctx, w.RunID, w, deferredCode, message, now)
		}
		published, cancelErr := tx.CancelRunOnWaitingExpiredTx(ctx, w.RunID, w, deferredCode, code, message, now)
		if cancelErr != nil {
			return cancelErr
		}
		hadEvents = published
		return nil
	})
	if err != nil {
		e.logger.Warn("expire waiting call failed", "waiting_call_id", w.ID, "err", err)
		return
	}
	if !expiredRow {
		return
	}
	if hadEvents && e.hooks.OnPublishRun != nil {
		e.hooks.OnPublishRun(w.RunID)
	}
	// 等待超时取消 Run 或 media_batch 等待超时后，联动触发外部清理（如取消未提交批次项，避免批次继续扣费）。
	if (hadEvents || NormalizeKind(w) == agentdto.WaitingCallKindMediaBatch) && e.hooks.OnRunExpired != nil && strings.TrimSpace(w.RunID) != "" {
		e.hooks.OnRunExpired(ctx, w.RunID, w)
	}
}

func expiryCodesForWaiting(w *agentmodel.WaitingCall) (errorCode, message, deferredCode string) {
	switch NormalizeKind(w) {
	case agentdto.WaitingCallKindApproval:
		return "waiting_approval_expired", "等待审批已过期", agentdto.ToolDeferredApprovalExpired
	case agentdto.WaitingCallKindMedia, agentdto.WaitingCallKindMediaBatch:
		return "waiting_media_expired", "等待媒体生成已超时", agentdto.ToolDeferredTimeout
	default:
		return "waiting_input_expired", "等待表单已过期", agentdto.ToolDeferredTimeout
	}
}
