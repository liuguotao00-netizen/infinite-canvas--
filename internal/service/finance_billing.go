package service

import (
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// RecordImageBillingUsage 固化图片供应商用量（结算前独立步骤）。
func RecordImageBillingUsage(orderID string, usage *model.ImageBillingUsage) error {
	return repository.RecordImageBillingUsage(orderID, usage)
}

// RecordBillingTokenUsage 从上游响应解析 Token 用量并写入账单。
func RecordBillingTokenUsage(orderID string, responseBody []byte) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return errors.New("账单 ID 不能为空")
	}
	order, err := repository.GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if order == nil || order.BillingMode != model.BillingModeToken {
		return nil
	}
	if len(responseBody) == 0 {
		return errors.New("缺少上游响应，无法记录 Token 用量")
	}
	parsed := ParseTokenUsageFromResponse(responseBody, order.Capability)
	return repository.RecordBillingTokenUsage(orderID, repository.BillingTokenUsageRecord{
		InputTokens: parsed.InputTokens, OutputTokens: parsed.OutputTokens,
		CachedTokens: parsed.CachedTokens, CacheWriteTokens: parsed.CacheWriteTokens,
		Available: parsed.Available, Source: billingUsageSourceProvider,
	})
}

// ReserveBillingForModel 按报价预授权并落 billing_order。channelID 在跟随渠道售价时必填。
func ReserveBillingForModel(userID, idempotencyKey, modelKey, capability, channelID string, quantity int64, resolution string, context map[string]string, imageInputs, imageOutputs int64, refVideoCount, refVideoSeconds int64, taskID, scene string, priceTierID ...string) (*model.BillingOrder, error) {
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	pinnedTier := ""
	if len(priceTierID) > 0 {
		pinnedTier = strings.TrimSpace(priceTierID[0])
	}
	quote, err := QuoteModelPrice(QuoteRequest{
		UserID: userID, ModelKey: modelKey, ChannelID: channelID, PriceTierID: pinnedTier, Quantity: quantity, Resolution: resolution,
		Context: context, ImageInputs: imageInputs, ImageOutputs: imageOutputs,
		ReferenceVideoCount: refVideoCount, ReferenceVideoSeconds: refVideoSeconds,
	})
	if err != nil {
		return nil, err
	}
	pool := ResolveConsumePool(capability)
	if capability == "" {
		pool = ResolveConsumePool(quote.Capability)
	}
	var imagePricingJSON string
	if quote.ImagePricing != nil {
		raw, _ := json.Marshal(quote.ImagePricing)
		imagePricingJSON = string(raw)
	}
	billingAccountID := model.PersonalAccountID(userID)
	membershipID := ""
	if context != nil {
		membershipID = strings.TrimSpace(context["teamMembershipId"])
		if membershipID != "" {
			billingAccountID = model.TeamMemberAccountID(membershipID)
		}
	}
	reserved := quote.ReservedHoldMicrocredits
	if reserved <= 0 {
		reserved = quote.AmountMicrocredits
	}
	chargeLimit := quote.ChargeLimitMicrocredits
	if chargeLimit <= 0 {
		chargeLimit = quote.AmountMicrocredits
	}
	order := &model.BillingOrder{
		UserID: userID, IdempotencyKey: idempotencyKey, ModelKey: quote.ModelKey,
		ChannelID: quote.ChannelID, TierID: quote.TierID, PriceVersion: quote.PriceVersion, GroupCode: quote.GroupCode,
		Capability: quote.Capability, Pool: string(pool), BillingMode: quote.BillingMode, PriceCurrency: quote.PriceCurrency,
		UnitPriceMicrocredits: quote.UnitPriceMicrocredits, MultiplierBasisPoints: quote.MultiplierBPS, Quantity: quote.Quantity,
		ReservedAmountMicrocredits: reserved, AmountMicrocredits: chargeLimit,
		Status: model.BillingStatusReserved, BillingAccountID: billingAccountID, MembershipID: membershipID,
		TaskID: strings.TrimSpace(taskID), Scene: strings.TrimSpace(scene),
		PriceSelectorJSON: quote.PriceSelectorJSON, CurrencyRateMicrocredits: quote.CurrencyRateMicrocredits,
		ChargeLimitSet: true, ChargeLimitMicrocredits: chargeLimit,
		InputTokenPriceMicrocredits: quote.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: quote.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits: quote.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: quote.CacheWriteTokenPriceMicrocredits,
		TokenPriceRulesJSON: quote.TokenPriceRulesJSON, VideoFormulaTokens: quote.VideoFormulaTokens,
		ImageInputImages: quote.ImageInputImages, ImageMaxOutputImages: quote.ImageMaxOutputImages,
		ImagePricingJSON: imagePricingJSON,
		BillingCostSnapshot: model.BillingCostSnapshot{
			CostPricing: quote.CostPricing, CostBillingMode: quote.CostBillingMode, CostQuantity: quote.Quantity,
		},
	}
	return repository.ReserveBillingOrder(order)
}

func MarkBillingUncertain(orderID, message string) error {
	return taskBilling().MarkBillingUncertain(orderID, message)
}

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
		"settledOrders": settled, "revenueMicrocredits": revenue, "costMicrocredits": cost,
		"profitMicrocredits": profit, "profitMargin": margin,
	}
}

func IsBillingPriceError(err error) bool {
	return errors.Is(err, ErrModelPriceNotConfigured) || errors.Is(err, ErrGroupFXNotConfigured)
}