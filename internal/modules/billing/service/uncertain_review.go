package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/billingrules"
)

// AdminSettlementEvidenceRequest 是管理员人工核对结算/恢复补扣必须携带的证据与备注。
type AdminSettlementEvidenceRequest struct {
	ReviewVersion      string `json:"reviewVersion"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	DurationMs         int64  `json:"durationMs"`
	InputTokens        int64  `json:"inputTokens"`
	OutputTokens       int64  `json:"outputTokens"`
	CachedTokens       int64  `json:"cachedTokens"`
	CacheWriteTokens   int64  `json:"cacheWriteTokens"`
	ProviderRequestID  string `json:"providerRequestId"`
	Note               string `json:"note"`
	Action             string `json:"action,omitempty"`
}

// AdminRefundUncertainRequest 是待核对账单人工退款请求。
type AdminRefundUncertainRequest struct {
	ReviewVersion string `json:"reviewVersion"`
	Note          string `json:"note"`
}

// AdminReconcileBillingRequest 是管理员发起账单核查的请求。核查不自动取消任务。
type AdminReconcileBillingRequest struct {
	ReviewVersion string `json:"reviewVersion"`
	Note          string `json:"note"`
}

func requireBillingAdmin(actor usersdto.Actor) error {
	if strings.TrimSpace(actor.ID) == "" {
		return kernel.Unauthorized("请先登录")
	}
	if strings.ToLower(strings.TrimSpace(actor.Role)) != "admin" {
		return kernel.Forbidden("仅管理员可执行计费人工核对")
	}
	return nil
}

// manualSettlementAmount 根据请求证据和订单快照解析人工核定金额与需回写的证据字段。
// 非 Token 账单受预授权金额与正数消费上限双约束；Token 按量账单放宽至正数 ChargeLimit，
// 无消费上限时受 billingrules.MaxManualTokenSettlementMicrocredits 单笔安全上限约束。
func manualSettlementAmount(order *billingdto.BillingOrder, req AdminSettlementEvidenceRequest) (int64, error) {
	if req.AmountMicrocredits < 0 || req.DurationMs < 0 || req.InputTokens < 0 || req.OutputTokens < 0 || req.CachedTokens < 0 || req.CacheWriteTokens < 0 {
		return 0, kernel.BadRequest("核对证据不能为负数")
	}
	resolve := func(amount int64) (int64, error) {
		if err := validateManualSettlementAmountLimit(order, amount); err != nil {
			return 0, kernel.BadRequest(err.Error())
		}
		return amount, nil
	}
	hasTokens := req.InputTokens > 0 || req.OutputTokens > 0 || req.CachedTokens > 0 || req.CacheWriteTokens > 0
	if req.AmountMicrocredits == 0 && req.DurationMs == 0 && !hasTokens {
		if !HasDirectSettlementEvidence(order) {
			return 0, kernel.BadRequest("必须提供核定金额、实测时长或 Token 使用量证据")
		}
		if order.BillingMode == billingdto.BillingModeImageUsage {
			if order.ActualAmountMicrocredits > 0 {
				return resolve(order.ActualAmountMicrocredits)
			}
			patch, resolvedOrder, err := computeSettlementPatchForOrder(order, billingdto.SettlementEvidence{Capability: order.Capability}, 0)
			if err != nil {
				return 0, kernel.BadRequest("结算金额无法核定：" + err.Error())
			}
			amount, err := resolve(patch.ActualMicro)
			if err != nil {
				return 0, err
			}
			order.Quantity = resolvedOrder.Quantity
			order.UncappedAmountMicrocredits = resolvedOrder.UncappedAmountMicrocredits
			return amount, nil
		}
		if order.ActualAmountMicrocredits > 0 {
			return resolve(order.ActualAmountMicrocredits)
		}
		if order.BillingMode == billingdto.BillingModeFixedRequest {
			return resolve(order.ReservedAmountMicrocredits)
		}
		if order.BillingMode == billingdto.BillingModeToken {
			evidence := billingdto.SettlementEvidence{
				Capability: order.Capability,
				TokenUsage: &billingdto.SettlementTokenUsage{
					InputTokens:      order.InputTokens,
					OutputTokens:     order.OutputTokens,
					CachedTokens:     order.CachedTokens,
					CacheWriteTokens: order.CacheWriteTokens,
					Available:        true,
				},
			}
			patch, resolvedOrder, err := computeSettlementPatchForOrder(order, evidence, 0)
			if err != nil {
				return 0, kernel.BadRequest("结算金额无法核定：" + err.Error())
			}
			amount, err := resolve(patch.ActualMicro)
			if err != nil {
				return 0, err
			}
			order.Quantity = resolvedOrder.Quantity
			order.TokenPriceRule = resolvedOrder.TokenPriceRule
			order.UncappedAmountMicrocredits = resolvedOrder.UncappedAmountMicrocredits
			return amount, nil
		}
		return 0, kernel.BadRequest("必须提供核定金额、实测时长或 Token 使用量证据")
	}
	if req.AmountMicrocredits > 0 {
		return resolve(req.AmountMicrocredits)
	}
	switch order.BillingMode {
	case billingdto.BillingModePerSecond:
		if req.DurationMs <= 0 {
			return 0, kernel.BadRequest("按秒计费必须提供实测时长（durationMs）")
		}
		seconds := billingrules.MillisToCeilSeconds(req.DurationMs)
		if order.Capability == "audio" {
			patch, resolvedOrder, err := computeSettlementPatchForOrder(order, billingdto.SettlementEvidence{Capability: order.Capability}, req.DurationMs)
			if err != nil {
				return 0, kernel.BadRequest("结算金额无法核定：" + err.Error())
			}
			amount, err := resolve(patch.ActualMicro)
			if err != nil {
				return 0, err
			}
			order.BusinessQuantity = seconds
			order.Quantity = resolvedOrder.Quantity
			order.UncappedAmountMicrocredits = resolvedOrder.UncappedAmountMicrocredits
			return amount, nil
		}
		// 按实测视频时长核对时透传订单已固化的参考视频秒数，确保用户实收与独立成本口径一致。
		evidence := billingdto.SettlementEvidence{
			Capability:            order.Capability,
			VideoSeconds:          seconds,
			ReferenceVideoSeconds: order.ReferenceVideoSeconds,
		}
		patch, resolvedOrder, err := computeSettlementPatchForOrder(order, evidence, 0)
		if err != nil {
			return 0, kernel.BadRequest("结算金额无法核定：" + err.Error())
		}
		amount, err := resolve(patch.ActualMicro)
		if err != nil {
			return 0, err
		}
		order.BusinessQuantity = seconds
		order.Quantity = resolvedOrder.Quantity
		order.UncappedAmountMicrocredits = resolvedOrder.UncappedAmountMicrocredits
		return amount, nil
	case billingdto.BillingModeToken:
		if !hasTokens || req.OutputTokens <= 0 && order.Capability == "video" {
			return 0, kernel.BadRequest("Token 计费必须提供输入/输出 Token 用量证据")
		}
		order.InputTokens = req.InputTokens
		order.OutputTokens = req.OutputTokens
		order.CachedTokens = req.CachedTokens
		order.CacheWriteTokens = req.CacheWriteTokens
		order.UsageAvailable = true
		order.UsageSource = "admin_evidence"
		evidence := billingdto.SettlementEvidence{Capability: order.Capability, TokenUsage: &billingdto.SettlementTokenUsage{
			InputTokens: req.InputTokens, OutputTokens: req.OutputTokens,
			CachedTokens: req.CachedTokens, CacheWriteTokens: req.CacheWriteTokens, Available: true,
		}}
		patch, resolvedOrder, err := computeSettlementPatchForOrder(order, evidence, 0)
		if err != nil {
			return 0, kernel.BadRequest("结算金额无法核定：" + err.Error())
		}
		amount, err := resolve(patch.ActualMicro)
		if err != nil {
			return 0, err
		}
		order.Quantity = resolvedOrder.Quantity
		order.TokenPriceRule = resolvedOrder.TokenPriceRule
		order.UncappedAmountMicrocredits = resolvedOrder.UncappedAmountMicrocredits
		return amount, nil
	default:
		return 0, kernel.BadRequest("当前计费模式必须提供核定金额（amountMicrocredits）")
	}
}

func reviewResultFromLocked(tx *gorm.DB, snapshots TaskSnapshotReader, order *billingdto.BillingOrder, outcome, reason, msg string) (BillingReviewResult, error) {
	task, err := loadBillingReviewTask(tx, snapshots, order)
	if err != nil {
		return BillingReviewResult{}, err
	}
	decision := decideBillingReview(order, task)
	return BillingReviewResult{
		ID: order.ID, Outcome: outcome, Status: order.Status, Reason: reason, Msg: msg,
		ReviewVersion: decision.ReviewVersion, AllowedActions: decision.AllowedActions, TaskStatus: decision.TaskStatus,
		StillRunning: decision.TaskActive && (order.Status == billingdto.BillingStatusReserved || order.Status == billingdto.BillingStatusRunning),
	}, nil
}

// SettleUncertainBillingOrder 管理员人工核对结算待核对账单：必须提供金额/时长/使用量证据与备注，
// 状态迁移走 CAS 状态机并写管理员审计。
func SettleUncertainBillingOrder(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	return SettleUncertainBillingOrderWithMetrics(store, actor, orderID, req, snapshots, nil)
}

func SettleUncertainBillingOrderWithMetrics(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest, snapshots TaskSnapshotReader, metrics *observability.Metrics) (BillingReviewResult, error) {
	result, err := settleUncertainBillingOrder(store, actor, orderID, req, snapshots)
	recordBillingReviewAction(metrics, BillingReviewActionSettle, result, err)
	return result, err
}

func settleUncertainBillingOrder(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return BillingReviewResult{}, err
	}
	if err := requireBillingAdmin(actor); err != nil {
		return BillingReviewResult{}, err
	}
	orderID = strings.TrimSpace(orderID)
	note := strings.TrimSpace(req.Note)
	if orderID == "" {
		return BillingReviewResult{}, kernel.BadRequest("账单 ID 无效")
	}
	if note == "" {
		return BillingReviewResult{}, kernel.BadRequest("请填写核对备注")
	}
	var result BillingReviewResult
	err := store.Transaction(func(tx *gorm.DB) error {
		order, task, err := lockBillingReviewTargets(tx, snapshots, orderID)
		if err != nil {
			return err
		}
		decision := decideBillingReview(order, task)
		if err := requireReviewVersion(req.ReviewVersion, decision.ReviewVersion); err != nil {
			return err
		}
		if order.Status != billingdto.BillingStatusUncertain {
			return kernel.Conflict("仅待核对账单可人工结算")
		}
		if decision.TaskActive {
			return kernel.Conflict("任务仍在执行，不能直接结算")
		}
		amount, err := manualSettlementAmount(order, req)
		if err != nil {
			return err
		}
		if err := applyManualSettlementPatch(tx, order, amount, note, req.ProviderRequestID); err != nil {
			if errors.Is(err, billingrepository.ErrBillingStateConflict) {
				return kernel.Conflict("账单状态已变化，请刷新后重试")
			}
			return err
		}
		if err := billingrepository.UpdateBillingOrderResolutionInTx(tx, order.ID, actor.ID, note); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "billing_order.settle_uncertain", "billing_order", order.ID, "人工核对结算待核对账单", map[string]any{
			"orderId": order.ID, "amountMicrocredits": amount, "durationMs": req.DurationMs,
			"inputTokens": req.InputTokens, "outputTokens": req.OutputTokens, "note": note,
		}); err != nil {
			return err
		}
		order.ResolvedBy = actor.ID
		order.ResolutionNote = note
		result, err = reviewResultFromLocked(tx, snapshots, order, "settled", "", "人工核对结算完成")
		return err
	})
	return result, err
}

// RefundUncertainBillingOrder 管理员对待核对账单人工退款（仅 uncertain → refunded，带备注与审计）。
func RefundUncertainBillingOrder(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminRefundUncertainRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	return RefundUncertainBillingOrderWithMetrics(store, actor, orderID, req, snapshots, nil)
}

func RefundUncertainBillingOrderWithMetrics(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminRefundUncertainRequest, snapshots TaskSnapshotReader, metrics *observability.Metrics) (BillingReviewResult, error) {
	result, err := refundUncertainBillingOrder(store, actor, orderID, req, snapshots)
	recordBillingReviewAction(metrics, BillingReviewActionRefund, result, err)
	return result, err
}

func refundUncertainBillingOrder(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminRefundUncertainRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return BillingReviewResult{}, err
	}
	if err := requireBillingAdmin(actor); err != nil {
		return BillingReviewResult{}, err
	}
	orderID = strings.TrimSpace(orderID)
	note := strings.TrimSpace(req.Note)
	if orderID == "" {
		return BillingReviewResult{}, kernel.BadRequest("账单 ID 无效")
	}
	if note == "" {
		return BillingReviewResult{}, kernel.BadRequest("请填写退款备注")
	}
	var result BillingReviewResult
	err := store.Transaction(func(tx *gorm.DB) error {
		order, task, err := lockBillingReviewTargets(tx, snapshots, orderID)
		if err != nil {
			return err
		}
		decision := decideBillingReview(order, task)
		if err := requireReviewVersion(req.ReviewVersion, decision.ReviewVersion); err != nil {
			return err
		}
		if order.Status != billingdto.BillingStatusUncertain {
			return kernel.Conflict("仅待核对账单可人工退款")
		}
		if decision.TaskActive {
			return kernel.Conflict("任务仍在执行，不能直接退款")
		}
		entry := billingdto.CreditLedgerEntry{
			UserID: order.UserID, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
			Type: billingdto.CreditLedgerRefund, Note: note,
		}
		if err := billingrepository.NewStore(tx).RefundLockedOrderInTx(tx, order, note, entry); err != nil {
			if errors.Is(err, billingrepository.ErrBillingStateConflict) {
				return kernel.Conflict("账单状态已变化，请刷新后重试")
			}
			return err
		}
		if err := billingrepository.UpdateBillingOrderResolutionInTx(tx, order.ID, actor.ID, note); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "billing_order.refund_uncertain", "billing_order", order.ID, "人工退款待核对账单", map[string]any{
			"orderId": order.ID, "note": note,
		}); err != nil {
			return err
		}
		order.ResolvedBy = actor.ID
		order.ResolutionNote = note
		result, err = reviewResultFromLocked(tx, snapshots, order, "refunded", "", "预授权算力已退回")
		return err
	})
	return result, err
}

// RestoreRefundedBillingCharge 管理员显式对已退款账单按证据补扣或免除（写审计，不自动触发）。
func RestoreRefundedBillingCharge(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	return RestoreRefundedBillingChargeWithMetrics(store, actor, orderID, req, snapshots, nil)
}

func RestoreRefundedBillingChargeWithMetrics(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest, snapshots TaskSnapshotReader, metrics *observability.Metrics) (BillingReviewResult, error) {
	result, err := restoreRefundedBillingCharge(store, actor, orderID, req, snapshots)
	action := BillingReviewActionRestoreCharge
	if strings.TrimSpace(req.Action) == "waive" {
		action = BillingReviewActionRestoreWaive
	}
	recordBillingReviewAction(metrics, action, result, err)
	return result, err
}

func restoreRefundedBillingCharge(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return BillingReviewResult{}, err
	}
	if err := requireBillingAdmin(actor); err != nil {
		return BillingReviewResult{}, err
	}
	orderID = strings.TrimSpace(orderID)
	note := strings.TrimSpace(req.Note)
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "charge"
	}
	if orderID == "" {
		return BillingReviewResult{}, kernel.BadRequest("账单 ID 无效")
	}
	if note == "" {
		return BillingReviewResult{}, kernel.BadRequest("请填写补扣备注")
	}
	if action != "charge" && action != "waive" {
		return BillingReviewResult{}, kernel.BadRequest("恢复动作只能为 charge 或 waive")
	}
	var result BillingReviewResult
	err := store.Transaction(func(tx *gorm.DB) error {
		order, task, err := lockBillingReviewTargets(tx, snapshots, orderID)
		if err != nil {
			return err
		}
		decision := decideBillingReview(order, task)
		if err := requireReviewVersion(req.ReviewVersion, decision.ReviewVersion); err != nil {
			return err
		}
		if order.Status != billingdto.BillingStatusRefunded {
			return kernel.Conflict("仅已退款账单可恢复补扣或免除")
		}
		if action == "waive" {
			if err := billingrepository.UpdateBillingOrderResolutionInTx(tx, order.ID, actor.ID, note); err != nil {
				return err
			}
			if err := audit.AppendAdminAudit(tx, actor.ID, "billing_order.restore_waive", "billing_order", order.ID, "管理员免除已退款账单补扣", map[string]any{
				"orderId": order.ID, "note": note, "action": "waive",
			}); err != nil {
				return err
			}
			order.ResolvedBy = actor.ID
			order.ResolutionNote = note
			result, err = reviewResultFromLocked(tx, snapshots, order, "waived", "", "已免除补扣，账单保持已退款")
			return err
		}
		if err := restoreRefundedLockedOrderChargeInTx(tx, actor, order, req); err != nil {
			return err
		}
		result, err = reviewResultFromLocked(tx, snapshots, order, "charged", "", "已按证据补扣")
		return err
	})
	return result, err
}

// RestoreRefundedOrderChargeInTx 供恢复失败任务等联合事务复用唯一的已退款账单补扣逻辑：
// 调用方必须按统一锁序先预锁算力账户再进入本函数；本函数锁定账单行并执行 CAS 补扣、写流水与管理员审计，
// 余额不足或状态冲突时直接返回错误并回滚事务，绝不白送。
func RestoreRefundedOrderChargeInTx(tx *gorm.DB, actor usersdto.Actor, orderID string, req AdminSettlementEvidenceRequest) (*billingdto.BillingOrder, error) {
	if tx == nil {
		return nil, errors.New("补扣缺少事务")
	}
	if err := requireBillingAdmin(actor); err != nil {
		return nil, err
	}
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil, kernel.BadRequest("账单 ID 无效")
	}
	if strings.TrimSpace(req.Note) == "" {
		return nil, kernel.BadRequest("请填写补扣备注")
	}
	order, err := billingrepository.LockBillingOrder(tx, orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.BadRequest("账单不存在")
		}
		return nil, err
	}
	if order.Status != billingdto.BillingStatusRefunded {
		return nil, kernel.Conflict("仅已退款账单可恢复补扣或免除")
	}
	if err := restoreRefundedLockedOrderChargeInTx(tx, actor, order, req); err != nil {
		return nil, err
	}
	return order, nil
}

// restoreRefundedLockedOrderChargeInTx 是已退款账单补扣的唯一账务核心实现（人工核对与恢复失败任务共用）。
func restoreRefundedLockedOrderChargeInTx(tx *gorm.DB, actor usersdto.Actor, order *billingdto.BillingOrder, req AdminSettlementEvidenceRequest) error {
	note := strings.TrimSpace(req.Note)
	amount, err := manualSettlementAmount(order, req)
	if err != nil {
		return err
	}
	if err := refreshOrderCostFromStoredUsage(order); err != nil {
		return kernel.BadRequest("成本核算失败：" + err.Error())
	}
	if err := billingrepository.NewStore(tx).RestoreRefundedOrderWithAmountInTx(tx, order, amount, note, req.ProviderRequestID); err != nil {
		if errors.Is(err, billingrepository.ErrBillingStateConflict) {
			return kernel.Conflict("账单状态已变化，请刷新后重试")
		}
		return err
	}
	if err := billingrepository.UpdateBillingOrderResolutionInTx(tx, order.ID, actor.ID, note); err != nil {
		return err
	}
	if err := audit.AppendAdminAudit(tx, actor.ID, "billing_order.restore_refunded", "billing_order", order.ID, "管理员恢复已退款账单补扣", map[string]any{
		"orderId": order.ID, "amountMicrocredits": amount, "durationMs": req.DurationMs,
		"inputTokens": req.InputTokens, "outputTokens": req.OutputTokens, "note": note, "action": "charge",
	}); err != nil {
		return err
	}
	order.ResolvedBy = actor.ID
	order.ResolutionNote = note
	return nil
}
