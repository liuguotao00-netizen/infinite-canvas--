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

// ActiveWaitingCallsForRun 按 (created_at ASC, id ASC) 查询指定 Run 当前仍处于 status="waiting" 的活跃等待列表，
// 并返回队首活跃等待指针（若全部已完成则返回 nil），供多媒体等待屏障统一汇聚判定。
func (e *Engine) ActiveWaitingCallsForRun(ctx context.Context, store Store, runID string) (*agentmodel.WaitingCall, []agentmodel.WaitingCall, error) {
	if store == nil {
		store = e.store
	}
	runID = strings.TrimSpace(runID)
	if store == nil || runID == "" {
		return nil, nil, nil
	}
	rows, err := store.ListActiveWaitingCallsForRun(ctx, runID)
	if err != nil || len(rows) == 0 {
		return nil, rows, err
	}
	head := rows[0]
	return &head, rows, nil
}

// WakeDecision 汇总 Multi-Wait 屏障汇聚后的唯一唤醒与状态推进决策，
// 供 projectApprovalWaiting / projectReadyWaitingCore / wakeWaitingRunIfNeeded / wakeRunAfterMediaBatch / persistCanvasObservation 共用。
type WakeDecision struct {
	ShouldWake      bool
	NextWaitingID   string
	NextRunStatus   string
	NextActiveTask  string
	ClearActiveList bool
}

// DecideRunWakeUpTx 在持有 Run 行锁的事务内按 Multi-Wait 屏障统一计算唤醒决策：
//   - 若同 Run 仍有未完成（status=="waiting"）的兄弟等待，绝不唤醒，仅将指针推进至队首活跃等待；
//   - 仅当全部活跃等待均脱离 waiting 态、存在未消费 ready 等待且当前 Run 处于停驻态时，返回 ShouldWake=true 并清零 ActiveTaskIDs。
func (e *Engine) DecideRunWakeUpTx(ctx context.Context, store Store, runID, currentStatus, currentWaitingID string) (WakeDecision, error) {
	if store == nil {
		store = e.store
	}
	nextActive, _, err := e.ActiveWaitingCallsForRun(ctx, store, runID)
	if err != nil {
		return WakeDecision{}, err
	}
	if nextActive != nil {
		nextStatus := currentStatus
		if agentservice.IsWaitingStatus(currentStatus) {
			nextStatus = RunStatusForWaiting(nextActive)
		}
		return WakeDecision{
			ShouldWake:     false,
			NextWaitingID:  nextActive.ID,
			NextRunStatus:  nextStatus,
			NextActiveTask: strings.TrimSpace(nextActive.TaskID),
		}, nil
	}
	readyCalls, err := store.ListUnconsumedReadyWaitingCallsForRun(ctx, runID)
	if err != nil {
		return WakeDecision{}, err
	}
	if len(readyCalls) > 0 {
		anchorID := readyCalls[0].ID
		shouldWake := agentservice.IsWaitingStatus(currentStatus)
		nextStatus := currentStatus
		if shouldWake {
			nextStatus = agentdto.RunStatusQueued
		}
		return WakeDecision{
			ShouldWake:      shouldWake,
			NextWaitingID:   anchorID,
			NextRunStatus:   nextStatus,
			NextActiveTask:  "",
			ClearActiveList: true,
		}, nil
	}
	return WakeDecision{
		ShouldWake:      false,
		NextWaitingID:   strings.TrimSpace(currentWaitingID),
		NextRunStatus:   currentStatus,
		NextActiveTask:  "",
		ClearActiveList: true,
	}, nil
}

// LookupWaitingIDForCard 读取审批卡当前关联的等待记录 ID，供待核对结果关联使用。
func (e *Engine) LookupWaitingIDForCard(ctx context.Context, store Store, card agentdto.ActionCard) string {
	if store == nil {
		store = e.store
	}
	if store == nil {
		return ""
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}
	if card.Intent.Runtime == "api" {
		run, found, err := store.GetRun(ctx, card.Intent.RunID)
		if err == nil && found && run != nil && run.WaitingCallID != "" {
			return run.WaitingCallID
		}
	}
	if w, found, err := store.GetWaitingCallByApproval(ctx, card.Approval.ID); err == nil && found && w != nil {
		return w.ID
	}
	return ""
}

// FailObservedMediaCard 在 MediaWaiterPool 遇到永久错误或连续观察失败达上限时收敛 Attempt 为 failed 并释放未终态 Run 的等待。
func (e *Engine) FailObservedMediaCard(
	ctx context.Context,
	card agentdto.ActionCard,
	taskID string,
	observeErr error,
	finishApprovalWaiting func(ctx context.Context, card *agentdto.ActionCard, decision string, executed bool, outcome string, result map[string]any),
) {
	if e == nil || e.store == nil || strings.TrimSpace(card.Attempt.ID) == "" {
		return
	}
	msg := "媒体任务观察失败"
	if observeErr != nil && strings.TrimSpace(observeErr.Error()) != "" {
		msg = observeErr.Error()
	}
	res := map[string]any{
		"ok":      false,
		"code":    "media_observe_failed",
		"taskId":  strings.TrimSpace(taskID),
		"message": msg,
	}
	raw, _ := json.Marshal(res)
	_ = e.store.FinishAction(ctx, card.Attempt.ID, agentdto.AttemptStateFailed, string(raw))
	if finishApprovalWaiting != nil && card.Intent.Runtime == "api" && strings.TrimSpace(card.Intent.RunID) != "" {
		run, found, getErr := e.store.GetRun(ctx, card.Intent.RunID)
		if getErr == nil && found && run != nil && !agentservice.IsTerminalStatus(run.Status) {
			finishApprovalWaiting(ctx, &card, "approved", false, agentdto.ToolStatusFailed, res)
		}
	}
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
