package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

// AdminBillingBatchItem 是批量核对中的单条目标。
type AdminBillingBatchItem struct {
	ID                 string `json:"id"`
	Action             string `json:"action"`
	ReviewVersion      string `json:"reviewVersion"`
	Note               string `json:"note"`
	AmountMicrocredits int64  `json:"amountMicrocredits,omitempty"`
	DurationMs         int64  `json:"durationMs,omitempty"`
	InputTokens        int64  `json:"inputTokens,omitempty"`
	OutputTokens       int64  `json:"outputTokens,omitempty"`
	CachedTokens       int64  `json:"cachedTokens,omitempty"`
	CacheWriteTokens   int64  `json:"cacheWriteTokens,omitempty"`
	ProviderRequestID  string `json:"providerRequestId,omitempty"`
}

// AdminBillingBatchReviewRequest 批量核查/结算/退款请求。不允许批量补扣。
type AdminBillingBatchReviewRequest struct {
	Items []AdminBillingBatchItem `json:"items"`
	Note  string                  `json:"note"`
}

// BillingBatchItemResult 按请求顺序返回的单条处理结果。
type BillingBatchItemResult struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
	Status  string `json:"status,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Msg     string `json:"msg,omitempty"`
}

// BillingBatchReviewResult 批量核对汇总。局部业务失败按项返回，不把整批标成成功。
type BillingBatchReviewResult struct {
	Items           []BillingBatchItemResult `json:"items"`
	SucceededCount  int                      `json:"succeededCount"`
	ProcessingCount int                      `json:"processingCount"`
	FailedCount     int                      `json:"failedCount"`
}

func ReviewBillingOrders(store *gorm.DB, actor usersdto.Actor, req AdminBillingBatchReviewRequest, snapshots TaskSnapshotReader) (BillingBatchReviewResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return ReviewBillingOrdersWithQuerier(ctx, store, actor, req, nil, snapshots)
}

func ReviewBillingOrdersWithQuerier(ctx context.Context, store *gorm.DB, actor usersdto.Actor, req AdminBillingBatchReviewRequest, querier TaskExecutorQuerier, snapshots TaskSnapshotReader) (BillingBatchReviewResult, error) {
	return ReviewBillingOrdersWithQuerierMetrics(ctx, store, actor, req, querier, snapshots, nil)
}

func ReviewBillingOrdersWithQuerierMetrics(ctx context.Context, store *gorm.DB, actor usersdto.Actor, req AdminBillingBatchReviewRequest, querier TaskExecutorQuerier, snapshots TaskSnapshotReader, metrics *observability.Metrics) (BillingBatchReviewResult, error) {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
	}
	if store != nil {
		store = store.WithContext(ctx)
	}
	if err := requireTaskSnapshots(snapshots); err != nil {
		return BillingBatchReviewResult{}, err
	}
	if err := requireBillingAdmin(actor); err != nil {
		return BillingBatchReviewResult{}, err
	}
	sharedNote := strings.TrimSpace(req.Note)
	if len(req.Items) == 0 {
		return BillingBatchReviewResult{}, kernel.BadRequest("请选择要处理的计费订单")
	}
	if len(req.Items) > 100 {
		return BillingBatchReviewResult{}, kernel.BadRequest("单次最多处理 100 条计费订单")
	}
	seen := map[string]string{}
	clean := make([]AdminBillingBatchItem, 0, len(req.Items))
	for _, raw := range req.Items {
		id := strings.TrimSpace(raw.ID)
		action := strings.TrimSpace(raw.Action)
		if id == "" {
			return BillingBatchReviewResult{}, kernel.BadRequest("计费订单 ID 无效")
		}
		if action != BillingReviewActionReconcile && action != BillingReviewActionSettle && action != BillingReviewActionRefund {
			return BillingBatchReviewResult{}, kernel.BadRequest("批量核对仅支持 reconcile、settle 或 refund")
		}
		if prev, ok := seen[id]; ok {
			if prev != action {
				return BillingBatchReviewResult{}, kernel.Conflict("同一账单不能在一批中执行冲突动作")
			}
			continue
		}
		seen[id] = action
		item := raw
		item.ID = id
		item.Action = action
		if strings.TrimSpace(item.Note) == "" {
			item.Note = sharedNote
		}
		clean = append(clean, item)
	}
	if len(clean) == 0 {
		return BillingBatchReviewResult{}, kernel.BadRequest("请选择要处理的计费订单")
	}
	if len(clean) > 100 {
		return BillingBatchReviewResult{}, kernel.BadRequest("单次最多处理 100 条计费订单")
	}
	result := BillingBatchReviewResult{Items: make([]BillingBatchItemResult, 0, len(clean))}
	for _, item := range clean {
		row := applyBillingBatchItem(ctx, store, actor, item, querier, snapshots, metrics)
		result.Items = append(result.Items, row)
		switch row.Outcome {
		case "failed":
			result.FailedCount++
		case "processing", "review":
			result.ProcessingCount++
		default:
			result.SucceededCount++
		}
	}
	return result, nil
}

func applyBillingBatchItem(ctx context.Context, store *gorm.DB, actor usersdto.Actor, item AdminBillingBatchItem, querier TaskExecutorQuerier, snapshots TaskSnapshotReader, metrics *observability.Metrics) BillingBatchItemResult {
	note := strings.TrimSpace(item.Note)
	if note == "" {
		return BillingBatchItemResult{ID: item.ID, Outcome: "failed", Reason: "invalid", Msg: "请填写核对依据"}
	}
	var (
		review BillingReviewResult
		err    error
	)
	switch item.Action {
	case BillingReviewActionReconcile:
		review, err = ReconcileBillingOrderWithQuerierMetrics(ctx, store, actor, item.ID, AdminReconcileBillingRequest{ReviewVersion: item.ReviewVersion, Note: note}, querier, snapshots, metrics)
	case BillingReviewActionSettle:
		review, err = SettleUncertainBillingOrderWithMetrics(store, actor, item.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: item.ReviewVersion, AmountMicrocredits: item.AmountMicrocredits, DurationMs: item.DurationMs,
			InputTokens: item.InputTokens, OutputTokens: item.OutputTokens, CachedTokens: item.CachedTokens,
			CacheWriteTokens: item.CacheWriteTokens, ProviderRequestID: item.ProviderRequestID, Note: note,
		}, snapshots, metrics)
	case BillingReviewActionRefund:
		review, err = RefundUncertainBillingOrderWithMetrics(store, actor, item.ID, AdminRefundUncertainRequest{ReviewVersion: item.ReviewVersion, Note: note}, snapshots, metrics)
	}
	if err != nil {
		reason := "failed"
		var appErr *kernel.AppError
		if errors.As(err, &appErr) {
			reason = string(appErr.Reason)
			return BillingBatchItemResult{ID: item.ID, Outcome: "failed", Reason: reason, Msg: appErr.Message}
		}
		return BillingBatchItemResult{ID: item.ID, Outcome: "failed", Reason: "failed", Msg: "处理失败"}
	}
	return BillingBatchItemResult{ID: review.ID, Outcome: review.Outcome, Status: review.Status, Reason: review.Reason, Msg: review.Msg}
}
