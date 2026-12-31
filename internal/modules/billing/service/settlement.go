package service

import (
	"context"
	"errors"
	"net"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/taskstate"
)

// SettlementSources 的查询必须沿用账单锁所在的事务。
type SettlementSources struct {
	VideoSeconds     func(tx *gorm.DB, taskID, userID string) (int64, error)
	LatestUsage      func(tx *gorm.DB, orderID, userID string) (SettlementUsage, error)
	SuccessfulCreate func(tx *gorm.DB, orderID string) (bool, error)
	IsUpstreamStatus func(error) bool
	Metrics          *observability.Metrics
}

func (s SettlementSources) recordBillingTransition(from, to string) {
	if s.Metrics == nil || s.Metrics.TaskStateTransitions == nil {
		return
	}
	s.Metrics.TaskStateTransitions.WithLabelValues("billing", from, to).Inc()
}

type SettlementUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
}

func (s SettlementSources) evidence(tx *gorm.DB, order *billingdto.BillingOrder) (repository.SettlementEvidence, error) {
	var data repository.SettlementEvidence
	switch order.BillingMode {
	case billingdto.BillingModePerSecond:
		if order.Capability == "audio" && order.Quantity > 0 {
			return data, nil
		}
		if strings.TrimSpace(order.TaskID) == "" {
			return data, errors.New("账单缺少 taskId")
		}
		seconds, err := s.VideoSeconds(tx, order.TaskID, order.UserID)
		data.VideoSeconds = seconds
		return data, err
	case billingdto.BillingModeToken:
		if order.UsageAvailable && (order.Capability != "video" || order.OutputTokens > 0) {
			return data, nil
		}
		usage, err := s.LatestUsage(tx, order.ID, order.UserID)
		if err != nil && !order.UsageAvailable {
			return data, err
		}
		data.Usage = repository.BillingTokenUsage(usage)
	}
	return data, nil
}

func RefundBilling(tx *gorm.DB, orderID, note string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	return repository.NewStore(tx).RefundBillingOrder(orderID, note)
}

func (s SettlementSources) SettleBilling(tx *gorm.DB, orderID, requestID string) error {
	return s.settle(tx, orderID, requestID, nil)
}

func (s SettlementSources) settle(tx *gorm.DB, orderID, requestID string, durationMs *int64) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	if durationMs != nil && *durationMs <= 0 {
		return errors.New("音频实际时长不可用，无法按秒结算")
	}
	store := repository.NewStore(tx)
	order, err := store.GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if order != nil {
		switch order.Status {
		case billingdto.BillingStatusSettled:
			return nil
		case billingdto.BillingStatusRefunded:
			// 已退款账单禁止普通结算隐式补扣；仅管理员 restore-refunded 的 charge 可恢复扣款。
			return nil
		}
	}
	audioMs := int64(0)
	if durationMs != nil {
		audioMs = *durationMs
	}
	_, err = store.SettleBillingAtomic(orderID, func(readTx *gorm.DB, locked *billingdto.BillingOrder) (repository.BillingSettlePatch, error) {
		if strings.TrimSpace(requestID) != "" {
			locked.ProviderRequestID = strings.TrimSpace(requestID)
		}
		evidence, evidenceErr := s.evidence(readTx, locked)
		if evidenceErr != nil {
			return repository.BillingSettlePatch{}, evidenceErr
		}
		dtoEvidence := billingdto.SettlementEvidence{Capability: locked.Capability, VideoSeconds: evidence.VideoSeconds}
		if evidence.Usage.Available {
			dtoEvidence.TokenUsage = &billingdto.SettlementTokenUsage{
				InputTokens: evidence.Usage.InputTokens, OutputTokens: evidence.Usage.OutputTokens,
				CachedTokens: evidence.Usage.CachedTokens, CacheWriteTokens: evidence.Usage.CacheWriteTokens,
				Available: true,
			}
		}
		patch, _, computeErr := settlementEvidenceForOrder(locked, dtoEvidence, audioMs)
		if computeErr != nil {
			return repository.BillingSettlePatch{}, computeErr
		}
		return patch, nil
	})
	return err
}

// BillingFailureRequiresReview 结合任务显式派发态（taskstate.Dispatch*）与错误类型判定失败账单是否须转入 uncertain 人工核对：
//   - dispatchState 为 sending / unknown / accepted 时无条件转人工核对，严禁静默退款；
//   - dispatchState 为 pending 时，只要非取消/超时且非不确定上游 HTTP 状态码，且无成功建单记录，明确返回 false 允许安全退款；
//   - dispatchState 为空时回退类型化错误与日志建单核对。
func (s SettlementSources) BillingFailureRequiresReview(tx *gorm.DB, orderID, dispatchState string, cause error) bool {
	if strings.TrimSpace(orderID) == "" {
		return false
	}
	order, err := repository.NewStore(tx).GetBillingOrder(orderID)
	if err != nil || order == nil || order.Status == billingdto.BillingStatusUncertain {
		return true
	}
	state := strings.TrimSpace(dispatchState)
	switch state {
	case taskstate.DispatchSending, taskstate.DispatchUnknown, taskstate.DispatchAccepted:
		return true
	case taskstate.DispatchPending:
		if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
			return true
		}
		var netErr net.Error
		if errors.As(cause, &netErr) && netErr.Timeout() {
			return true
		}
		var upstreamErr taskstate.UpstreamHTTPStatusError
		if errors.As(cause, &upstreamErr) && upstreamErr != nil && !taskstate.IsDefinitiveRejectionStatus(upstreamErr.UpstreamHTTPStatus()) {
			return true
		}
		if s.SuccessfulCreate == nil {
			return false
		}
		created, err := s.SuccessfulCreate(tx, orderID)
		return err != nil || created
	default:
		if BillingFailureUncertain(cause) {
			return true
		}
		if order.BillingMode == billingdto.BillingModeImageUsage && !taskstate.IsDefinitiveUnsubmittedError(cause) && s.IsUpstreamStatus != nil && s.IsUpstreamStatus(cause) {
			return true
		}
		if s.SuccessfulCreate == nil {
			return false
		}
		// 证据查询失败不能认定上游未创建任务。
		created, err := s.SuccessfulCreate(tx, orderID)
		return err != nil || created
	}
}
