package service

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/taskreview"
	"mfncanvas/internal/shared/taskstate"
)

const (
	BillingReviewActionReconcile     = "reconcile"
	BillingReviewActionSettle        = "settle"
	BillingReviewActionRefund        = "refund"
	BillingReviewActionRestoreCharge = "restore_charge"
	BillingReviewActionRestoreWaive  = "restore_waive"
)

// BillingReviewDecision 描述账单当前允许的人工动作与并发版本。
type BillingReviewDecision struct {
	ReviewVersion     string   `json:"reviewVersion"`
	AllowedActions    []string `json:"allowedActions"`
	BlockedReason     string   `json:"blockedReason,omitempty"`
	TaskStatus        string   `json:"taskStatus,omitempty"`
	TaskActive        bool     `json:"taskActive"`
	ProviderSubmitted bool     `json:"providerSubmitted"`
	Delivered         bool     `json:"delivered"`
	EvidenceAvailable bool     `json:"evidenceAvailable"`
	ReviewReason      string   `json:"reviewReason,omitempty"`
	BillingUnit       string   `json:"billingUnit,omitempty"`
}

// BillingReviewResult 是单条核查/结算/退款/补扣后的最新账单视图。
type BillingReviewResult struct {
	ID             string   `json:"id"`
	Outcome        string   `json:"outcome"`
	Status         string   `json:"status"`
	Reason         string   `json:"reason,omitempty"`
	Msg            string   `json:"msg,omitempty"`
	ReviewVersion  string   `json:"reviewVersion,omitempty"`
	AllowedActions []string `json:"allowedActions,omitempty"`
	TaskStatus     string   `json:"taskStatus,omitempty"`
	StillRunning   bool     `json:"stillRunning,omitempty"`
	QueryKind      string   `json:"queryKind,omitempty"`
	QueryMessage   string   `json:"queryMessage,omitempty"`
}

func billingReviewVersion(order *billingdto.BillingOrder, task *taskreview.Snapshot) string {
	if order == nil {
		return ""
	}
	parts := []string{
		order.ID, order.Status, order.UpdatedAt, order.ErrorText, order.ProviderRequestID,
		order.TaskID, order.UsageSource, order.ResolutionNote, order.ResolvedBy,
		itoa64(order.ReservedAmountMicrocredits), itoa64(order.ActualAmountMicrocredits),
		itoa64(order.RefundedAmountMicrocredits), itoa64(order.Quantity),
		itoa64(order.InputTokens), itoa64(order.OutputTokens), itoa64(order.CachedTokens), itoa64(order.CacheWriteTokens),
	}
	if task != nil {
		parts = append(parts, task.ID, task.Status, task.ProviderRequestID, task.SettlementEvidenceJSON, task.UpdatedAt.String(), task.BillingOrderID, task.UserID)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func taskIsActive(status string) bool {
	switch taskstate.TaskStatus(strings.TrimSpace(status)) {
	case taskstate.TaskStatusQueued, taskstate.TaskStatusRunning:
		return true
	default:
		return false
	}
}

func taskIsTerminal(status string) bool {
	switch taskstate.TaskStatus(strings.TrimSpace(status)) {
	case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
		return true
	default:
		return false
	}
}

func billingUnitForMode(mode string) string {
	switch mode {
	case billingdto.BillingModePerSecond:
		return "durationMs"
	case billingdto.BillingModeToken:
		return "token"
	case billingdto.BillingModeImageUsage:
		return "image"
	default:
		return "microcredits"
	}
}

// HasDirectSettlementEvidence 是判断订单自身是否具备可直接无参核定结算证据的唯一权威函数：
//   - fixed_request：存在正数预授权或实收金额；
//   - image_usage：已落库非空 ImageUsageJSON；
//   - token / per_second / 其他按量模式：仅当 UsageAvailable=true 且已有正数实收金额或正数 Token 用量时返回 true。
//
// 同时驱动 decideBillingReview.EvidenceAvailable 与 manualSettlementAmount 无参直结分支，杜绝前后端口径分裂导致 400 死锁。
func HasDirectSettlementEvidence(order *billingdto.BillingOrder) bool {
	if order == nil {
		return false
	}
	switch order.BillingMode {
	case billingdto.BillingModeFixedRequest:
		return order.ReservedAmountMicrocredits > 0 || order.ActualAmountMicrocredits > 0
	case billingdto.BillingModeImageUsage:
		return strings.TrimSpace(order.ImageUsageJSON) != ""
	default:
		if !order.UsageAvailable {
			return false
		}
		if order.ActualAmountMicrocredits > 0 {
			return true
		}
		if order.BillingMode == billingdto.BillingModeToken {
			return order.InputTokens > 0 || order.OutputTokens > 0 || order.CachedTokens > 0 || order.CacheWriteTokens > 0
		}
		return false
	}
}

func decideBillingReview(order *billingdto.BillingOrder, task *taskreview.Snapshot) BillingReviewDecision {
	decision := BillingReviewDecision{
		AllowedActions:    []string{},
		BillingUnit:       billingUnitForMode(order.BillingMode),
		ReviewReason:      strings.TrimSpace(order.ErrorText),
		EvidenceAvailable: HasDirectSettlementEvidence(order),
	}
	if task != nil {
		decision.TaskStatus = task.Status
		decision.TaskActive = taskIsActive(task.Status)
		decision.ProviderSubmitted = strings.TrimSpace(task.ProviderRequestID) != "" || strings.TrimSpace(order.ProviderRequestID) != ""
		evidence := billingdto.DecodeSettlementEvidence(task.SettlementEvidenceJSON)
		decision.Delivered = evidence.Delivered
		if decision.ReviewReason == "" {
			decision.ReviewReason = strings.TrimSpace(evidence.Summary)
		}
	} else {
		decision.ProviderSubmitted = strings.TrimSpace(order.ProviderRequestID) != ""
	}
	decision.ReviewVersion = billingReviewVersion(order, task)
	switch order.Status {
	case billingdto.BillingStatusReserved, billingdto.BillingStatusRunning:
		decision.AllowedActions = []string{BillingReviewActionReconcile}
		if decision.TaskActive {
			decision.BlockedReason = "任务仍在执行，只能核查，不能直接结算或退款"
		} else if task == nil && strings.TrimSpace(order.TaskID) != "" {
			decision.BlockedReason = "关联任务缺失，需人工核查后处理"
		}
	case billingdto.BillingStatusUncertain:
		if decision.TaskActive {
			decision.AllowedActions = []string{BillingReviewActionReconcile}
			decision.BlockedReason = "任务仍在执行，只能核查，不能直接结算或退款"
		} else {
			decision.AllowedActions = []string{BillingReviewActionReconcile, BillingReviewActionSettle, BillingReviewActionRefund}
		}
	case billingdto.BillingStatusRefunded:
		decision.AllowedActions = []string{BillingReviewActionRestoreCharge, BillingReviewActionRestoreWaive}
	case billingdto.BillingStatusSettled:
		decision.BlockedReason = "已结算账单不可再核对改写"
	}
	return decision
}

func requireReviewVersion(expected, actual string) error {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return kernel.BadRequest("缺少核对版本 reviewVersion")
	}
	if expected != actual {
		return kernel.Conflict("账单核对版本已变化，请刷新后重试")
	}
	return nil
}

func recordBillingReviewAction(metrics *observability.Metrics, action string, result BillingReviewResult, err error) {
	metrics.IncBillingReviewAction(action, billingReviewMetricOutcome(result, err))
}

func billingReviewMetricOutcome(result BillingReviewResult, err error) string {
	if err != nil {
		return "failed"
	}
	switch strings.TrimSpace(result.Outcome) {
	case "settled", "charged":
		return "settled"
	case "refunded":
		return "refunded"
	case "uncertain", "review":
		return "uncertain"
	case "unchanged", "waived":
		return "unchanged"
	case "processing":
		return "processing"
	}
	switch strings.TrimSpace(result.Status) {
	case billingdto.BillingStatusSettled:
		return "settled"
	case billingdto.BillingStatusRefunded:
		return "refunded"
	case billingdto.BillingStatusUncertain:
		return "uncertain"
	default:
		return "unchanged"
	}
}

// lockBillingReviewTargets 按算力账户 → 任务 → 账单顺序加锁（credit_accounts → tasks → billing_orders），并复核归属。
func lockBillingReviewTargets(tx *gorm.DB, snapshots TaskSnapshotReader, orderID string) (*billingdto.BillingOrder, *taskreview.Snapshot, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return nil, nil, err
	}
	preview, err := billingrepository.GetBillingOrderInTx(tx, orderID)
	if err != nil {
		return nil, nil, err
	}
	if preview == nil {
		return nil, nil, kernel.NotFound("账单不存在")
	}
	if err := billingrepository.LockOrderCreditAccountInTx(tx, orderID); err != nil {
		return nil, nil, err
	}
	var task *taskreview.Snapshot
	if taskID := strings.TrimSpace(preview.TaskID); taskID != "" {
		task, err = snapshots.Lock(tx, taskID)
		if err != nil {
			return nil, nil, err
		}
	}
	order, err := billingrepository.LockBillingOrder(tx, orderID)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil, kernel.NotFound("账单不存在")
		}
		return nil, nil, err
	}
	if task != nil {
		if strings.TrimSpace(task.UserID) != "" && task.UserID != order.UserID {
			return nil, nil, kernel.Conflict("任务与计费订单归属不一致")
		}
		if oid := strings.TrimSpace(task.BillingOrderID); oid != "" && oid != order.ID {
			return nil, nil, kernel.Conflict("任务与计费订单归属不一致")
		}
	}
	return order, task, nil
}

func loadBillingReviewTask(tx *gorm.DB, snapshots TaskSnapshotReader, order *billingdto.BillingOrder) (*taskreview.Snapshot, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return nil, err
	}
	if order == nil || strings.TrimSpace(order.TaskID) == "" {
		return nil, nil
	}
	return snapshots.Get(tx, order.TaskID)
}
