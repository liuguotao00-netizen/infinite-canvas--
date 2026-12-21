package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/platform/observability"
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

func (s SettlementSources) RestoreRefundedBilling(_ *gorm.DB, orderID, _ string) error {
	// 普通晚到成功、作品恢复与自动任务不得隐式补扣已退款账单；仅管理员 restore-refunded 的 charge 可恢复扣款。
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	return nil
}

func (s SettlementSources) SettleBilling(tx *gorm.DB, orderID, requestID string) error {
	return s.settle(tx, orderID, requestID, nil)
}

func (s SettlementSources) SettleBillingWithAudioDuration(tx *gorm.DB, orderID, requestID string, durationMs int64) error {
	return s.settle(tx, orderID, requestID, &durationMs)
}

func (s SettlementSources) settle(tx *gorm.DB, orderID, requestID string, durationMs *int64) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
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
	if durationMs != nil {
		return store.SettleBillingOrderWithAudioDuration(s.evidence, orderID, requestID, *durationMs)
	}
	return store.SettleBillingOrder(s.evidence, orderID, requestID)
}

func (s SettlementSources) SettleBillingOrder(tx *gorm.DB, orderID string) error {
	err := s.SettleBilling(tx, orderID, "")
	if err != nil {
		_ = MarkBillingUncertain(tx, orderID, err.Error())
	}
	return err
}

func (s SettlementSources) BillingFailureRequiresReview(tx *gorm.DB, orderID, _ string, cause error) bool {
	if strings.TrimSpace(orderID) == "" {
		return false
	}
	if BillingFailureUncertain(cause) {
		return true
	}
	order, err := repository.NewStore(tx).GetBillingOrder(orderID)
	if err != nil || order == nil || order.Status == billingdto.BillingStatusUncertain {
		return true
	}
	if order.BillingMode == billingdto.BillingModeImageUsage && s.IsUpstreamStatus(cause) {
		return true
	}
	// 证据查询失败不能认定上游未创建任务。
	created, err := s.SuccessfulCreate(tx, orderID)
	return err != nil || created
}
