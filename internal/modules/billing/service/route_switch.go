package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// RouteSwitchRequest 是任务在确认未提交上游后同步自动切换备用线路时的原子账务入参。
// BeforeAdjust 可选回调在确认价格不超原授权上限后、调整账户预占差额前执行（用于复核 Agent 轮次预算）。
type RouteSwitchRequest struct {
	OrderID               string
	TaskID                string
	UserID                string
	Capability            string
	LogicalModelID        string
	PricePolicy           string
	ChannelID             string
	ModelKey              string
	PriceTierID           string
	Quantity              int64
	BusinessQuantity      int64
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	BeforeAdjust          func(holdDelta int64) error
}

// RouteSwitchResult 是线路切换后账单的新快照投影。
type RouteSwitchResult struct {
	Order                *billingdto.BillingOrder
	AmountMicrocredits   int64
	ReservedMicrocredits int64
	PriceVersion         int64
	TierID               string
	ChannelID            string
	ModelKey             string
}

func routeSwitchConflict(message string) error {
	return kernel.NewBusinessError(kernel.ReasonConflict, message)
}

func parseBillingOrderCreatedAt(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil && !parsed.IsZero() {
			return parsed
		}
	}
	return fallback
}

// ApplyRouteSwitchInTx 在调用方事务内同步自动应用备用线路切换（对齐影策模型）：
//   - unified 模式：锁定原订单用户售价、预占、版本与消费上限不变，仅核验目标线路有效成本价档并更新线路与供应商成本快照；
//   - channel 模式：严格按原订单创建时间重算备用线路价格（含分时 TokenPriceRulesJSON 校验），
//     在原授权消费上限（ChargeLimit）与冻结上限内原子补扣或退回预占差额；超上限、余额不足或轮次预算不足立即返回错误并保持零改动，
//     绝不扩大原授权上限、绝不进入暂停确认态。
func (svc Pricing) ApplyRouteSwitchInTx(tx *gorm.DB, req RouteSwitchRequest) (*RouteSwitchResult, error) {
	if tx == nil {
		return nil, errors.New("线路切换缺少事务")
	}
	order, err := billingrepository.LockBillingOrder(tx, strings.TrimSpace(req.OrderID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, routeSwitchConflict("账单状态不允许切换线路")
		}
		return nil, err
	}
	if strings.TrimSpace(order.TaskID) != "" {
		if order.TaskID != strings.TrimSpace(req.TaskID) {
			return nil, routeSwitchConflict("账单与任务归属不一致")
		}
	} else if strings.TrimSpace(req.TaskID) != "" || strings.TrimSpace(order.Scene) != billingdto.SceneAgentDirectText {
		return nil, routeSwitchConflict("账单与任务归属不一致")
	}
	if order.UserID != strings.TrimSpace(req.UserID) {
		return nil, routeSwitchConflict("账单与账号归属不一致")
	}
	if order.Status != billingdto.BillingStatusReserved && order.Status != billingdto.BillingStatusRunning {
		return nil, routeSwitchConflict("账单状态不允许切换线路")
	}
	policy, err := NormalizePricePolicy(req.PricePolicy)
	if err != nil {
		return nil, routeSwitchConflict(err.Error())
	}
	orderPolicy, err := NormalizePricePolicy(order.PricePolicy)
	if err != nil {
		return nil, routeSwitchConflict("原账单价格策略无效")
	}
	if policy != orderPolicy {
		return nil, routeSwitchConflict("模型价格策略已变更，未切换线路")
	}
	channelID := strings.TrimSpace(req.ChannelID)
	modelKey := strings.TrimSpace(req.ModelKey)
	priceTierID := strings.TrimSpace(req.PriceTierID)
	if channelID == "" || modelKey == "" || priceTierID == "" {
		return nil, ErrModelPriceNotConfigured
	}
	// 换线路仍属于同一次任务：分时 Token 价格规则与用户分组均沿用原订单创建时刻。
	quoteAt := parseBillingOrderCreatedAt(order.CreatedAt, svc.now())
	quoteReq := QuoteRequest{
		UserID: req.UserID, ModelKey: modelKey, ChannelID: channelID, PriceTierID: priceTierID,
		LogicalModelID: strings.TrimSpace(req.LogicalModelID), PricePolicy: policy,
		Quantity: req.Quantity, BusinessQuantity: req.BusinessQuantity,
		Context: req.Context, ImageInputs: req.ImageInputs, ImageOutputs: req.ImageOutputs,
		ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
		At: quoteAt,
	}
	quoted, err := svc.quote(tx, quoteReq)
	if err != nil {
		return nil, err
	}
	if quoted == nil {
		return nil, ErrModelPriceNotConfigured
	}
	if strings.TrimSpace(quoted.Capability) != "" && strings.TrimSpace(order.Capability) != "" && quoted.Capability != order.Capability {
		return nil, routeSwitchConflict("备用线路能力与任务不匹配，未切换线路")
	}

	resolvedChannelID := strings.TrimSpace(quoted.ChannelID)
	if resolvedChannelID == "" {
		resolvedChannelID = channelID
	}
	resolvedModelKey := strings.TrimSpace(quoted.ModelKey)
	if resolvedModelKey == "" {
		resolvedModelKey = modelKey
	}
	now := svc.now().UTC().Format(time.RFC3339)

	// unified 模式：锁定用户售价、预占、版本与消费上限不变，仅更新实际线路与供应商成本快照。
	if policy == "unified" {
		if req.BeforeAdjust != nil {
			if err := req.BeforeAdjust(0); err != nil {
				return nil, err
			}
		}
		costUpdates, err := billingCostSnapshotUpdates(quoted)
		if err != nil {
			return nil, err
		}
		updates := map[string]any{
			"channel_id": resolvedChannelID,
			"model_key":  resolvedModelKey,
			"updated_at": now,
		}
		if quoted.VideoFormulaTokens > 0 {
			updates["video_formula_tokens"] = quoted.VideoFormulaTokens
		}
		for key, value := range costUpdates {
			updates[key] = value
		}
		if err := billingrepository.TransitionBillingOrderTx(tx, order.ID, order.Status, order.Status, updates); err != nil {
			return nil, err
		}
		updated, err := billingrepository.GetBillingOrderInTx(tx, order.ID)
		if err != nil {
			return nil, err
		}
		if updated == nil {
			return nil, routeSwitchConflict("账单状态不允许切换线路")
		}
		return &RouteSwitchResult{
			Order: updated, AmountMicrocredits: updated.AmountMicrocredits, ReservedMicrocredits: updated.ReservedAmountMicrocredits,
			PriceVersion: updated.PriceVersion, TierID: updated.TierID, ChannelID: resolvedChannelID, ModelKey: resolvedModelKey,
		}, nil
	}

	// channel 模式：核对重算价格、TokenPriceRulesJSON 与原授权上限，严禁超原 ChargeLimit 或冻结上限。
	newAmount := quoted.AmountMicrocredits
	if newAmount <= 0 {
		return nil, ErrModelPriceNotConfigured
	}
	newReserved := quoted.ReservedHoldMicrocredits
	if newReserved <= 0 {
		newReserved = newAmount
	}
	if quoted.BillingMode == billingdto.BillingModeToken && strings.TrimSpace(quoted.TokenPriceRulesJSON) != "" {
		var parsedRules []billingdto.BillingTokenPriceRule
		if err := json.Unmarshal([]byte(quoted.TokenPriceRulesJSON), &parsedRules); err != nil {
			return nil, routeSwitchConflict("备用线路分时 Token 价格快照无效")
		}
	}
	originalAmount := order.AmountMicrocredits
	if originalAmount <= 0 {
		originalAmount = order.ReservedAmountMicrocredits
	}
	originalReserved := order.ReservedAmountMicrocredits
	if originalReserved <= 0 {
		originalReserved = originalAmount
	}
	originalLimit := order.ChargeLimitMicrocredits
	if !order.ChargeLimitSet || originalLimit <= 0 {
		// 无显式消费上限的订单（如无上限 token 预占）以初始批准冻结上限为基准，
		// 避免首次降价切线压低后续切线额度。
		if order.AuthorizedHoldLimitMicrocredits > 0 {
			originalLimit = order.AuthorizedHoldLimitMicrocredits
		} else {
			originalLimit = max(originalAmount, originalReserved)
		}
	}
	originalHold := order.AuthorizedHoldLimitMicrocredits
	if originalHold <= 0 {
		originalHold = max(originalReserved, originalLimit)
	}
	if newAmount > originalLimit || newReserved > originalHold {
		return nil, routeSwitchConflict("备用线路报价超过已批准费用上限，未切换线路")
	}

	holdDelta := newReserved - originalReserved
	if req.BeforeAdjust != nil {
		if err := req.BeforeAdjust(holdDelta); err != nil {
			return nil, err
		}
	}

	var adjustment *billingrepository.BillingHoldAdjustment
	if holdDelta != 0 {
		note := "备用供应线路价格调整"
		if holdDelta < 0 {
			note = "备用供应线路预占差额释放"
		}
		adjusted, err := billingrepository.AdjustBillingOrderReserveInTx(tx, order, newReserved, resolvedChannelID, resolvedModelKey, note)
		if err != nil {
			return nil, err
		}
		adjustment = adjusted
	} else {
		adjustment = &billingrepository.BillingHoldAdjustment{
			ReservedAmountMicrocredits: newReserved,
			FromPreferredMicro:         order.FromPreferredMicro,
			FromGeneralMicro:           order.FromGeneralMicro,
		}
	}
	imageJSON, err := imagePricingJSON(quoted.ImagePricing)
	if err != nil {
		return nil, err
	}
	costUpdates, err := billingCostSnapshotUpdates(quoted)
	if err != nil {
		return nil, err
	}
	// 跨模式切入 per_second 时必须锁定消费上限，禁止保留 ChargeLimitSet=false 导致无上限透支。
	nextChargeLimitSet := order.ChargeLimitSet
	nextChargeLimit := order.ChargeLimitMicrocredits
	if quoted.BillingMode == billingdto.BillingModePerSecond && (!nextChargeLimitSet || nextChargeLimit <= 0) {
		nextChargeLimitSet = true
		nextChargeLimit = originalLimit
	}
	// 严禁扩大原授权消费上限与冻结上限：保留原账单已批准上限，仅替换实际线路与价格/成本/Token规则快照。
	updates := map[string]any{
		"channel_id":                           resolvedChannelID,
		"model_key":                            resolvedModelKey,
		"tier_id":                              quoted.TierID,
		"price_version":                        quoted.PriceVersion,
		"price_policy":                         quoted.PricePolicy,
		"group_code":                           quoted.GroupCode,
		"billing_mode":                         quoted.BillingMode,
		"price_currency":                       quoted.PriceCurrency,
		"reference_video_billed":               quoted.ReferenceVideoBilled,
		"business_quantity":                    quoted.BusinessQuantity,
		"reference_video_seconds":              quoted.ReferenceVideoSeconds,
		"unit_price_microcredits":              quoted.UnitPriceMicrocredits,
		"input_token_price_microcredits":       quoted.InputTokenPriceMicrocredits,
		"output_token_price_microcredits":      quoted.OutputTokenPriceMicrocredits,
		"cached_token_price_microcredits":      quoted.CachedTokenPriceMicrocredits,
		"cache_write_token_price_microcredits": quoted.CacheWriteTokenPriceMicrocredits,
		"multiplier_basis_points":              quoted.MultiplierBPS,
		"quantity":                             quoted.Quantity,
		"reserved_amount_microcredits":         adjustment.ReservedAmountMicrocredits,
		"amount_microcredits":                  quoted.AmountMicrocredits,
		"from_preferred_micro":                 adjustment.FromPreferredMicro,
		"from_general_micro":                   adjustment.FromGeneralMicro,
		"charge_limit_set":                     nextChargeLimitSet,
		"charge_limit_microcredits":            nextChargeLimit,
		"authorized_hold_limit_microcredits":   originalHold,
		"image_pricing_json":                   imageJSON,
		"image_input_images":                   quoted.ImageInputImages,
		"image_max_output_images":              quoted.ImageMaxOutputImages,
		"token_price_rules_json":               quoted.TokenPriceRulesJSON,
		"video_formula_tokens":                 quoted.VideoFormulaTokens,
		"price_selector_json":                  quoted.PriceSelectorJSON,
		"currency_rate_microcredits":           quoted.CurrencyRateMicrocredits,
		"updated_at":                           now,
	}
	for key, value := range costUpdates {
		updates[key] = value
	}
	if err := billingrepository.TransitionBillingOrderTx(tx, order.ID, order.Status, order.Status, updates); err != nil {
		return nil, err
	}
	updated, err := billingrepository.GetBillingOrderInTx(tx, order.ID)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, routeSwitchConflict("账单状态不允许切换线路")
	}
	return &RouteSwitchResult{
		Order: updated, AmountMicrocredits: updated.AmountMicrocredits, ReservedMicrocredits: updated.ReservedAmountMicrocredits,
		PriceVersion: updated.PriceVersion, TierID: updated.TierID, ChannelID: resolvedChannelID, ModelKey: resolvedModelKey,
	}, nil
}

func imagePricingJSON(pricing *pricevalue.ImagePricing) (string, error) {
	if pricing == nil {
		return "", nil
	}
	raw, err := json.Marshal(pricing)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func billingCostSnapshotUpdates(quoted *QuotedPrice) (map[string]any, error) {
	cost := quoted.CostPricing
	costImageRaw, err := json.Marshal(cost.ImagePricing)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"cost_configured":                                      cost.Configured,
		"cost_image_pricing":                                   string(costImageRaw),
		"cost_unit_price_microcredits":                         cost.UnitPriceMicrocredits,
		"cost_input_token_price_microcredits":                  cost.InputTokenPriceMicrocredits,
		"cost_output_token_price_microcredits":                 cost.OutputTokenPriceMicrocredits,
		"cost_cached_token_price_microcredits":                 cost.CachedTokenPriceMicrocredits,
		"cost_cache_write_token_price_microcredits":            cost.CacheWriteTokenPriceMicrocredits,
		"cost_reference_video_unit_price_microcredits":         cost.ReferenceVideoUnitPriceMicrocredits,
		"cost_reference_video_output_token_price_microcredits": cost.ReferenceVideoOutputTokenPriceMicrocredits,
		"cost_billing_mode":                                    quoted.CostBillingMode,
		"cost_quantity":                                        quoted.CostQuantity,
		"cost_amount_microcredits":                             quoted.CostAmountMicrocredits,
	}, nil
}
