package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/imagebilling"
	"mfncanvas/model"
	"mfncanvas/repository"
)

// ReserveBillingForModel 按报价预授权并落 billing_order。
func ReserveBillingForModel(userID, idempotencyKey, modelKey, capability string, quantity int64, resolution string, context map[string]string, imageInputs, imageOutputs int64) (*model.BillingOrder, error) {
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		if existing, err := repository.GetBillingOrderByIdempotency(idempotencyKey); err != nil {
			return nil, err
		} else if existing != nil {
			return existing, nil
		}
	}
	quote, err := QuoteModelPrice(QuoteRequest{
		UserID: userID, ModelKey: modelKey, Quantity: quantity, Resolution: resolution,
		Context: context, ImageInputs: imageInputs, ImageOutputs: imageOutputs,
	})
	if err != nil {
		return nil, err
	}
	pool := ResolveConsumePool(capability)
	if capability == "" {
		pool = ResolveConsumePool(quote.Capability)
	}
	rsvID, err := ReserveUserCredits(userID, pool, quote.Credits)
	if err != nil {
		return nil, err
	}
	var imagePricingJSON, imageUsageJSON string
	if quote.ImagePricing != nil {
		raw, _ := json.Marshal(quote.ImagePricing)
		imagePricingJSON = string(raw)
	}
	order := &model.BillingOrder{
		UserID:                     userID,
		IdempotencyKey:             idempotencyKey,
		ModelKey:                   quote.ModelKey,
		Capability:                 quote.Capability,
		Pool:                       string(pool),
		BillingMode:                quote.BillingMode,
		PriceCurrency:              quote.PriceCurrency,
		UnitPriceMicrocredits:      quote.UnitPriceMicrocredits,
		MultiplierBasisPoints:      quote.MultiplierBPS,
		Quantity:                   quote.Quantity,
		ReservedAmountMicrocredits: quote.AmountMicrocredits,
		AmountMicrocredits:         quote.AmountMicrocredits,
		Status:                     model.BillingStatusReserved,
		PoolReservationID:          rsvID,
		ImagePricingJSON:           imagePricingJSON,
		ImageUsageJSON:             imageUsageJSON,
		BillingCostSnapshot: model.BillingCostSnapshot{
			CostPricing:     quote.CostPricing,
			CostBillingMode: quote.CostBillingMode,
			CostQuantity:    quote.Quantity,
		},
	}
	if err := repository.CreateBillingOrder(order); err != nil {
		_ = ReleaseUserCredits(rsvID)
		return nil, err
	}
	return order, nil
}

func MarkBillingRunning(orderID, providerRequestID string) error {
	extra := map[string]any{}
	if providerRequestID != "" {
		extra["provider_request_id"] = providerRequestID
	}
	return repository.MarkBillingOrderStatus(orderID, model.BillingStatusRunning, extra)
}

// SettleBillingOrder 按实际用量结算；actualMicro<=0 时按预授权全额结清。
func SettleBillingOrder(orderID string, actualMicro int64, usage *model.ImageBillingUsage, actualSeconds int64, actualTokens int64) error {
	order, err := repository.GetBillingOrder(orderID)
	if err != nil || order == nil {
		return err
	}
	if order.Status == model.BillingStatusSettled || order.Status == model.BillingStatusRefunded {
		return nil
	}
	amount := actualMicro
	switch order.BillingMode {
	case model.BillingModeImageUsage:
		if usage != nil && order.ImagePricingJSON != "" {
			var pricing model.ImagePricing
			if json.Unmarshal([]byte(order.ImagePricingJSON), &pricing) == nil {
				if computed, err := imagebilling.Amount(&pricing, usage, order.MultiplierBasisPoints); err == nil {
					amount = computed
					raw, _ := json.Marshal(usage)
					order.ImageUsageJSON = string(raw)
				}
				// 尺寸不可用时回退预授权全额，避免卡在 reserved
			}
		}
	case model.BillingModePerSecond:
		if actualSeconds > 0 {
			if computed, err := creditAmount(order.UnitPriceMicrocredits, actualSeconds, order.MultiplierBasisPoints); err == nil {
				amount = computed
				order.Quantity = actualSeconds
			}
		}
	case model.BillingModeToken:
		if actualTokens > 0 {
			if computed, err := creditAmount(order.UnitPriceMicrocredits, actualTokens, order.MultiplierBasisPoints); err == nil {
				amount = computed
				order.Quantity = actualTokens
			}
		}
	}
	if amount <= 0 {
		amount = order.ReservedAmountMicrocredits
	}
	if amount > order.ReservedAmountMicrocredits {
		amount = order.ReservedAmountMicrocredits
	}
	if err := SettleUserCredits(order.PoolReservationID, model.MicroToCredits(amount)); err != nil {
		return err
	}
	refund := order.ReservedAmountMicrocredits - amount
	now := time.Now().UTC().Format(time.RFC3339)
	order.ActualAmountMicrocredits = amount
	order.RefundedAmountMicrocredits = refund
	order.Status = model.BillingStatusSettled
	order.SettledAt = now
	order.CostQuantity = order.Quantity
	if err := repository.UpdateBillingOrder(order); err != nil {
		return err
	}
	totalNote := "账单结算 " + order.ModelKey
	account, _ := repository.GetOrCreateCreditAccount(order.UserID)
	total := int64(0)
	if account != nil {
		total = account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
	}
	_, _ = repository.SaveCreditLog(model.CreditLog{
		ID: newID("credit"), UserID: order.UserID, Type: model.CreditLogTypeAIConsume,
		Amount: -model.MicroToCredits(amount), AmountMicrocredits: -amount,
		Balance: model.MicroToCredits(total), BalanceMicrocredits: total,
		Pool: order.Pool, Remark: totalNote, CreatedAt: now,
	})
	return nil
}

func RefundBillingOrder(orderID, note string) error {
	order, err := repository.GetBillingOrder(orderID)
	if err != nil || order == nil {
		return err
	}
	if order.Status == model.BillingStatusRefunded || order.Status == model.BillingStatusSettled {
		if order.Status == model.BillingStatusRefunded {
			return nil
		}
	}
	if order.PoolReservationID != "" && (order.Status == model.BillingStatusReserved || order.Status == model.BillingStatusRunning) {
		if err := ReleaseUserCredits(order.PoolReservationID); err != nil {
			return err
		}
	}
	order.Status = model.BillingStatusRefunded
	order.RefundedAmountMicrocredits = order.ReservedAmountMicrocredits
	order.Note = note
	return repository.UpdateBillingOrder(order)
}

// EstimateCostMicrocredits 用成本价估算成本（报表用）。
func EstimateCostMicrocredits(order *model.BillingOrder) int64 {
	if order == nil || !order.CostPricing.Configured {
		return 0
	}
	qty := order.CostQuantity
	if qty <= 0 {
		qty = order.Quantity
	}
	if qty <= 0 {
		qty = 1
	}
	unit := order.CostPricing.UnitPriceMicrocredits
	if order.CostBillingMode == model.BillingModeToken && order.CostPricing.OutputTokenPriceMicrocredits > 0 {
		unit = order.CostPricing.OutputTokenPriceMicrocredits
	}
	amount, err := creditAmount(unit, qty, 10000)
	if err != nil {
		return 0
	}
	return amount
}

func FinanceKPIFromOrders(orders []model.BillingOrder) map[string]any {
	var settled int
	var revenue, cost int64
	seen := map[string]bool{}
	for _, o := range orders {
		if o.Status != model.BillingStatusSettled {
			continue
		}
		if seen[o.ID] {
			continue
		}
		seen[o.ID] = true
		settled++
		revenue += o.ActualAmountMicrocredits
		cost += EstimateCostMicrocredits(&o)
	}
	var profit *int64
	var margin *float64
	if cost > 0 || revenue > 0 {
		p := revenue - cost
		profit = &p
		if revenue > 0 {
			m := float64(p) / float64(revenue) * 100
			margin = &m
		}
	}
	return map[string]any{
		"settledOrders":       settled,
		"revenueMicrocredits": revenue,
		"costMicrocredits":    cost,
		"profitMicrocredits":  profit,
		"profitMargin":        margin,
	}
}

func IsBillingPriceError(err error) bool {
	return errors.Is(err, ErrModelPriceNotConfigured) || errors.Is(err, ErrGroupFXNotConfigured)
}
