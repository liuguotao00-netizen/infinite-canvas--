package service

import (
	"encoding/json"
	"errors"
	"math"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// settlementChargeExceedsLimit 判断结算金额是否超过账单冻结的授权上限；超过时必须走待核对，禁止静默补扣或截断。
func settlementChargeExceedsLimit(order *billingdto.BillingOrder, amount int64) bool {
	if order == nil || amount < 0 {
		return false
	}
	return order.ChargeLimitMicrocredits > 0 && amount > order.ChargeLimitMicrocredits
}

// settlementTokenUsage 按账单已固化用量或任务证据解析实际 Token 用量；视频缺少上游用量时按提交时公式 Token 快照兜底。
func settlementTokenUsage(order *billingdto.BillingOrder, evidence billingdto.SettlementEvidence) (billingrules.TokenUsage, string, error) {
	usage := billingrules.TokenUsage{
		InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
		CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
		Available: order.UsageAvailable,
	}
	if evidence.TokenUsage != nil {
		if !evidence.TokenUsage.Available {
			usage = billingrules.TokenUsage{}
		} else {
			usage = billingrules.TokenUsage{
				InputTokens: evidence.TokenUsage.InputTokens, OutputTokens: evidence.TokenUsage.OutputTokens,
				CachedTokens: evidence.TokenUsage.CachedTokens, CacheWriteTokens: evidence.TokenUsage.CacheWriteTokens,
				Available: true,
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(order.Capability), "video") {
		if usage.Available && usage.OutputTokens > 0 {
			return billingrules.TokenUsage{OutputTokens: usage.OutputTokens, Available: true}, billingrules.UsageSourceProvider, nil
		}
		if order.VideoFormulaTokens > 0 {
			return billingrules.TokenUsage{OutputTokens: order.VideoFormulaTokens, Available: true}, billingrules.UsageSourceVideoFormula, nil
		}
		return usage, billingrules.UsageSourceProvider, errors.New("缺少视频 Token 用量")
	}
	if !usage.Available {
		return usage, billingrules.UsageSourceProvider, errors.New("缺少 Token 用量")
	}
	if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.CachedTokens < 0 || usage.CacheWriteTokens < 0 {
		return usage, billingrules.UsageSourceProvider, errors.New("Token 用量非法")
	}
	return usage, billingrules.UsageSourceProvider, nil
}

func settlementTokenConsumeNote(order *billingdto.BillingOrder, rule int, source string) string {
	note := "账单结算 " + order.ModelKey
	if rule > 0 {
		note = "按分时与上下文价格第 " + itoa64(int64(rule)) + " 条结算；" + note
	}
	if source == billingrules.UsageSourceVideoFormula {
		note = "按提交时的视频 Token 公式快照结算；" + note
	}
	return note
}

// costReferenceVideoBilled 判断供应商独立成本是否按参考视频计费：
//   - 仅视频的按秒/Token 成本模式支持参考视频成本；
//   - unified 模式下允许用户按固定按次（ReferenceVideoBilled=false）而渠道成本按秒/Token 收参考视频费，
//     此时依据订单固化的参考视频秒数与成本快照中的参考成本单价独立判定；
//   - 非 unified 模式下若订单标记 ReferenceVideoBilled=true，则强制启用参考成本校验，缺单价由 ValidateCostPricing 明确拦错。
func costReferenceVideoBilled(order *billingdto.BillingOrder, costMode string, refSeconds int64) bool {
	if order == nil || !strings.EqualFold(strings.TrimSpace(order.Capability), "video") {
		return false
	}
	mode := billingrules.NormalizeBillingMode(costMode)
	if mode != billingrules.BillingModePerSecond && mode != billingrules.BillingModeToken {
		return false
	}
	hasReferenceContext := order.ReferenceVideoBilled || refSeconds > 0
	switch mode {
	case billingrules.BillingModePerSecond:
		if order.CostPricing.ReferenceVideoUnitPriceMicrocredits > 0 && hasReferenceContext {
			return true
		}
		return order.ReferenceVideoBilled && !strings.EqualFold(strings.TrimSpace(order.PricePolicy), "unified")
	case billingrules.BillingModeToken:
		if order.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits > 0 && hasReferenceContext {
			return true
		}
		return order.ReferenceVideoBilled && !strings.EqualFold(strings.TrimSpace(order.PricePolicy), "unified")
	default:
		return false
	}
}

// settlementCostSnapshot 以独立成本价档/成本计费模式与实际（或公式）用量计算成本，不使用用户计费数量或用户倍率。
func settlementCostSnapshot(order *billingdto.BillingOrder, evidence billingdto.SettlementEvidence, imageUsage *billingdto.ImageBillingUsage, videoSeconds, refSeconds, audioSeconds int64) (billingrules.CostResult, error) {
	if order == nil || !order.CostPricing.Configured {
		return billingrules.CostResult{}, nil
	}
	costMode := strings.TrimSpace(order.CostBillingMode)
	if costMode == "" {
		costMode = order.BillingMode
	}
	capability := strings.ToLower(strings.TrimSpace(order.Capability))
	if capability == "video" {
		if videoSeconds <= 0 {
			videoSeconds = max(int64(0), order.BusinessQuantity)
		}
		if refSeconds <= 0 {
			refSeconds = max(int64(0), order.ReferenceVideoSeconds)
		}
	}
	if capability == "audio" && audioSeconds <= 0 {
		audioSeconds = max(int64(0), order.BusinessQuantity)
	}
	requestCount := max(int64(0), order.BusinessQuantity)
	if requestCount <= 0 && capability != "video" && capability != "audio" {
		requestCount = max(int64(0), order.Quantity)
	}
	usage := billingrules.CostUsage{
		Capability:            order.Capability,
		ReferenceVideoBilled:  costReferenceVideoBilled(order, costMode, refSeconds),
		RequestCount:          requestCount,
		VideoSeconds:          videoSeconds,
		AudioSeconds:          audioSeconds,
		ReferenceVideoSeconds: refSeconds,
		VideoFormulaTokens:    order.VideoFormulaTokens,
		ImageInputs:           order.ImageInputImages, ImageOutputs: order.ImageMaxOutputImages,
		TokenUsage: billingrules.TokenUsage{
			InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
			CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
			Available: order.UsageAvailable,
		},
	}
	if evidence.TokenUsage != nil && evidence.TokenUsage.Available {
		usage.TokenUsage = billingrules.TokenUsage{
			InputTokens: evidence.TokenUsage.InputTokens, OutputTokens: evidence.TokenUsage.OutputTokens,
			CachedTokens: evidence.TokenUsage.CachedTokens, CacheWriteTokens: evidence.TokenUsage.CacheWriteTokens,
			Available: true,
		}
	}
	if imageUsage != nil {
		usage.ImageUsage = billingrepository.BillingImageUsageProjection(imageUsage)
		usage.ImageInputs = imageUsage.InputImages
		usage.ImageOutputs = int64(len(imageUsage.Outputs))
	}
	return billingrules.ComputeCost(order.Capability, costMode, order.CostPricing, usage)
}

// refreshOrderCostFromStoredUsage 依据订单已固化的业务用量与参考视频事实重算独立成本快照（人工核对/恢复补扣共用同一规则）：
//   - 视频统一使用 order.BusinessQuantity（生成秒数）与 order.ReferenceVideoSeconds（参考视频秒数）；
//   - 音频统一使用 order.BusinessQuantity（音频秒数）；
//   - 成本侧是否计入参考视频由 costReferenceVideoBilled 独立判定，统一委托 billingrules.ComputeCost 计算。
func refreshOrderCostFromStoredUsage(order *billingdto.BillingOrder) error {
	if order == nil || !order.CostPricing.Configured {
		return nil
	}
	costMode := strings.TrimSpace(order.CostBillingMode)
	if costMode == "" {
		costMode = order.BillingMode
	}
	capability := strings.ToLower(strings.TrimSpace(order.Capability))
	var videoSeconds, audioSeconds, refSeconds int64
	switch capability {
	case "audio":
		audioSeconds = max(int64(0), order.BusinessQuantity)
	case "video":
		videoSeconds = max(int64(0), order.BusinessQuantity)
		refSeconds = max(int64(0), order.ReferenceVideoSeconds)
	}
	requestCount := max(int64(0), order.BusinessQuantity)
	if requestCount <= 0 && capability != "video" && capability != "audio" {
		requestCount = max(int64(0), order.Quantity)
	}
	usage := billingrules.CostUsage{
		Capability:            order.Capability,
		ReferenceVideoBilled:  costReferenceVideoBilled(order, costMode, refSeconds),
		RequestCount:          requestCount,
		VideoSeconds:          videoSeconds,
		AudioSeconds:          audioSeconds,
		ReferenceVideoSeconds: refSeconds,
		TokenUsage: billingrules.TokenUsage{
			InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
			CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
			Available: order.UsageAvailable,
		},
		VideoFormulaTokens: order.VideoFormulaTokens,
		ImageInputs:        order.ImageInputImages, ImageOutputs: order.ImageMaxOutputImages,
	}
	if raw := strings.TrimSpace(order.ImageUsageJSON); raw != "" {
		var parsed billingdto.ImageBillingUsage
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			usage.ImageUsage = billingrepository.BillingImageUsageProjection(&parsed)
			usage.ImageInputs = parsed.InputImages
			usage.ImageOutputs = int64(len(parsed.Outputs))
		}
	}
	result, err := billingrules.ComputeCost(order.Capability, costMode, order.CostPricing, usage)
	if err != nil {
		return err
	}
	order.CostQuantity = result.Quantity
	order.CostAmountMicrocredits = result.AmountMicrocredits
	return nil
}

// settlementEvidenceForOrder 是终态结算与人工核对共用的结算计算入口：
// 金额、计费数量、Token/图片/参考视频证据与独立成本快照均按 billing/service 唯一口径计算；
// 参考视频秒数统一以冻结在订单上的 order.ReferenceVideoSeconds 为唯一权威来源。
// 返回 businessFailure=true 表示业务性原因（证据缺失/非法/超过授权上限），调用方应在同一事务内置 uncertain；
// 返回 error 非空同样按业务失败处理，不回滚已经成功交付的任务。
func settlementEvidenceForOrder(order *billingdto.BillingOrder, evidence billingdto.SettlementEvidence, audioDurationMs int64) (billingrepository.BillingSettlePatch, bool, error) {
	if order == nil {
		return billingrepository.BillingSettlePatch{}, false, billingrepository.ErrBillingStateConflict
	}
	clone := *order
	capability := strings.ToLower(strings.TrimSpace(clone.Capability))
	if capability == "" {
		capability = strings.ToLower(strings.TrimSpace(evidence.Capability))
	}
	markUncertain := func(message string) (billingrepository.BillingSettlePatch, bool, error) {
		return billingrepository.BillingSettlePatch{}, true, errors.New(message)
	}
	videoSeconds := max(int64(0), evidence.VideoSeconds)
	refSeconds := max(int64(0), clone.ReferenceVideoSeconds)
	audioSeconds := billingrules.MillisToCeilSeconds(audioDurationMs)
	imageUsage := evidence.ImageUsage
	var amount int64
	note := ""
	switch strings.ToLower(strings.TrimSpace(clone.BillingMode)) {
	case billingdto.BillingModeImageUsage:
		if strings.TrimSpace(clone.ImageUsageJSON) == "" || strings.TrimSpace(clone.ImagePricingJSON) == "" {
			return markUncertain("缺少图片用量或定价快照")
		}
		var usage billingdto.ImageBillingUsage
		if err := json.Unmarshal([]byte(clone.ImageUsageJSON), &usage); err != nil {
			return markUncertain("图片用量快照无效")
		}
		if clone.ImageMaxOutputImages > 0 && int64(len(usage.Outputs)) > clone.ImageMaxOutputImages {
			return markUncertain("图片输出数量超过预授权上限，待核对")
		}
		var pricing pricevalue.ImagePricing
		if err := json.Unmarshal([]byte(clone.ImagePricingJSON), &pricing); err != nil {
			return markUncertain("图片定价快照无效")
		}
		computed, err := billingrules.Amount(billingrepository.BillingImagePricingProjection(&pricing), billingrepository.BillingImageUsageProjection(&usage), clone.MultiplierBasisPoints)
		if err != nil {
			return markUncertain(err.Error())
		}
		clone.Quantity = int64(len(usage.Outputs))
		clone.UncappedAmountMicrocredits = computed
		if computed > clone.ReservedAmountMicrocredits {
			*order = clone
			return markUncertain("图片实际费用超过预授权，待核对")
		}
		if settlementChargeExceedsLimit(&clone, computed) {
			*order = clone
			return markUncertain("图片实际费用超过授权上限，待核对")
		}
		amount = computed
		note = "图片按实际输入张数及逐张输出像素结算"
		imageUsage = &usage
	case billingdto.BillingModePerSecond:
		if capability == "audio" {
			if audioDurationMs > 0 {
				clone.Quantity = billingrules.MillisToCeilSeconds(audioDurationMs)
			}
			if clone.Quantity <= 0 {
				return markUncertain("缺少音频实际时长")
			}
			audioSeconds = clone.Quantity
		} else {
			if videoSeconds <= 0 {
				return markUncertain("缺少视频秒数")
			}
			seconds := videoSeconds
			if clone.ReferenceVideoBilled {
				if refSeconds <= 0 {
					return markUncertain("缺少参考视频秒数证据")
				}
				if refSeconds > math.MaxInt64-seconds {
					return markUncertain("计费参数无效")
				}
				seconds += refSeconds
			}
			clone.Quantity = seconds
		}
		computed, err := billingrules.CreditAmount(clone.UnitPriceMicrocredits, clone.Quantity, clone.MultiplierBasisPoints)
		if err != nil {
			return markUncertain(err.Error())
		}
		clone.UncappedAmountMicrocredits = computed
		if settlementChargeExceedsLimit(&clone, computed) {
			*order = clone
			return markUncertain("实际费用超过授权上限，待核对")
		}
		amount = computed
		note = "账单结算 " + clone.ModelKey
	case billingdto.BillingModeToken:
		usage, source, err := settlementTokenUsage(&clone, evidence)
		if err != nil {
			return markUncertain(err.Error())
		}
		prices, rule, err := clone.TokenPrices(usage.InputTokens)
		if err != nil {
			return markUncertain(err.Error())
		}
		computed, err := billingrules.TokenAmount(clone.MultiplierBasisPoints,
			billingrules.TokenTerms(capability, usage, billingrules.TokenPriceSet{
				Input: prices.Input, Output: prices.Output, Cached: prices.Cached, CacheWrite: prices.CacheWrite,
			})...)
		if err != nil {
			return markUncertain(err.Error())
		}
		clone.InputTokens, clone.OutputTokens = usage.InputTokens, usage.OutputTokens
		clone.CachedTokens, clone.CacheWriteTokens = usage.CachedTokens, usage.CacheWriteTokens
		clone.UsageAvailable, clone.UsageSource = usage.Available, source
		clone.TokenPriceRule = rule
		clone.Quantity = usage.OutputTokens
		clone.UncappedAmountMicrocredits = computed
		if settlementChargeExceedsLimit(&clone, computed) {
			// 超授权上限转 uncertain 前必须回写未截断金额与真实 Token 用量，供管理员核对并持久化落库。
			*order = clone
			return markUncertain("Token 实际费用超过授权上限，待核对")
		}
		amount = computed
		note = settlementTokenConsumeNote(&clone, rule, source)
		if amount > clone.ReservedAmountMicrocredits && source == billingrules.UsageSourceProvider {
			note = "Token 实际用量超过预授权，已补扣差额；" + note
		}
	default:
		amount = clone.ReservedAmountMicrocredits
		clone.UncappedAmountMicrocredits = amount
		note = "账单结算 " + clone.ModelKey
		if settlementChargeExceedsLimit(&clone, amount) {
			*order = clone
			return markUncertain("结算金额超过授权上限，待核对")
		}
	}
	if amount <= 0 {
		return markUncertain("结算金额非法")
	}
	costResult, costErr := settlementCostSnapshot(&clone, evidence, imageUsage, videoSeconds, refSeconds, audioSeconds)
	if costErr != nil {
		return markUncertain("成本核算失败：" + costErr.Error())
	}
	if clone.CostPricing.Configured {
		clone.CostQuantity = costResult.Quantity
		clone.CostAmountMicrocredits = costResult.AmountMicrocredits
		if strings.TrimSpace(clone.CostBillingMode) == "" {
			clone.CostBillingMode = costResult.BillingMode
		}
	} else {
		clone.CostQuantity = 0
		clone.CostAmountMicrocredits = 0
	}
	*order = clone
	if strings.TrimSpace(note) == "" {
		note = "账单结算 " + clone.ModelKey
	}
	return billingrepository.BillingSettlePatch{
		ActualMicro: amount,
		Consume: billingdto.CreditLedgerEntry{
			UserID: clone.UserID, Type: billingdto.CreditLedgerConsume,
			AmountMicrocredits: -amount, Pool: clone.Pool, Model: clone.ModelKey, Scene: clone.Scene, Note: note,
		},
	}, false, nil
}

// computeSettlementPatchForOrder 供人工核对路径在不落库时核定金额与规范订单快照；不修改调用方订单。
func computeSettlementPatchForOrder(order *billingdto.BillingOrder, evidence billingdto.SettlementEvidence, audioDurationMs int64) (billingrepository.BillingSettlePatch, billingdto.BillingOrder, error) {
	if order == nil {
		return billingrepository.BillingSettlePatch{}, billingdto.BillingOrder{}, billingrepository.ErrBillingStateConflict
	}
	clone := *order
	patch, _, err := settlementEvidenceForOrder(&clone, evidence, audioDurationMs)
	if err != nil {
		return billingrepository.BillingSettlePatch{}, billingdto.BillingOrder{}, err
	}
	return patch, clone, nil
}

// validateManualSettlementAmountLimit 统一校验管理员人工核定金额上限：
//   - 非 Token 账单：同时不超过预授权金额与正数授权消费上限 ChargeLimit；
//   - Token 按量账单：允许按真实用量超出估算预授权；若存在正数 ChargeLimit 则不得超过 ChargeLimit，
//     若无消费上限则受单笔安全上限 billingrules.MaxManualTokenSettlementMicrocredits 约束。
func validateManualSettlementAmountLimit(order *billingdto.BillingOrder, amountMicro int64) error {
	if order == nil {
		return billingrepository.ErrBillingStateConflict
	}
	if amountMicro <= 0 {
		return errors.New("结算金额必须大于 0")
	}
	if order.BillingMode == billingdto.BillingModeToken {
		if order.ChargeLimitMicrocredits > 0 {
			if amountMicro > order.ChargeLimitMicrocredits {
				return errors.New("核定金额不能超过授权消费上限")
			}
			return nil
		}
		if amountMicro > billingrules.MaxManualTokenSettlementMicrocredits {
			return errors.New("Token 人工核定金额不能超过单笔安全上限")
		}
		return nil
	}
	if order.ReservedAmountMicrocredits > 0 && amountMicro > order.ReservedAmountMicrocredits {
		return errors.New("核定金额不能超过预授权金额")
	}
	if order.ChargeLimitMicrocredits > 0 && amountMicro > order.ChargeLimitMicrocredits {
		return errors.New("核定金额不能超过授权消费上限")
	}
	return nil
}

// applyManualSettlementPatch 管理员人工核定金额结算：成本快照仍按订单业务用量与独立成本规则重算，不复用用户计费数量。
// 超限返回业务错误并回滚事务，账单保持待核对不静默扣超。
func applyManualSettlementPatch(tx *gorm.DB, order *billingdto.BillingOrder, amountMicro int64, note, providerRequestID string) error {
	if err := validateManualSettlementAmountLimit(order, amountMicro); err != nil {
		return err
	}
	if strings.TrimSpace(providerRequestID) != "" {
		order.ProviderRequestID = strings.TrimSpace(providerRequestID)
	}
	if err := refreshOrderCostFromStoredUsage(order); err != nil {
		return err
	}
	if strings.TrimSpace(note) == "" {
		note = "人工核对结算 " + order.ModelKey
	}
	entry := billingdto.CreditLedgerEntry{
		UserID: order.UserID, Type: billingdto.CreditLedgerConsume,
		AmountMicrocredits: -amountMicro, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene, Note: note,
	}
	return billingrepository.NewStore(tx).ApplySettlementToLockedOrder(tx, order, billingrepository.BillingSettlePatch{ActualMicro: amountMicro, Consume: entry})
}
