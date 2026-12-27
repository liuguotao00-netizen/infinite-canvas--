package service

import (
	"strconv"
	"strings"

	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// resolvedQuoteCharge 保存报价阶段统一推导的计费用量、业务用量与 Token 估算分类。
// CostReferenceVideoBilled 与 CostVideoFormulaTokens 按实际执行线路成本规则独立推导，
// 避免 unified 固定按次模式下成本侧为按秒/Token 时漏算参考视频成本。
type resolvedQuoteCharge struct {
	Charge                   billingrules.ChargeResult
	EstimatedInputTokens     int64
	CostReferenceVideoBilled bool
	CostVideoFormulaTokens   int64
}

// resolveQuotedCharge 是报价阶段唯一数量规则入口：业务秒数/请求数与计费用量分离，
// 用户侧与供应商成本侧的参考视频计费和视频 Token 公式估算在此按各自模式独立推导。
func resolveQuotedCharge(req QuoteRequest, capability, billingMode string, referenceVideoBilling bool, costMode string, costReferenceVideoBilling bool, estimateModelName string) (resolvedQuoteCharge, error) {
	capability = strings.ToLower(strings.TrimSpace(capability))
	mode := strings.ToLower(strings.TrimSpace(billingMode))
	normalizedCostMode := strings.ToLower(strings.TrimSpace(costMode))
	if normalizedCostMode == "" {
		normalizedCostMode = mode
	}
	business := req.BusinessQuantity
	if business <= 0 {
		business = req.Quantity
	}
	contextValue := func(key string) int64 {
		if req.Context == nil {
			return 0
		}
		return billingrules.ParsePositiveBillingInt64(req.Context[key])
	}
	videoSeconds := contextValue("videoSeconds")
	audioSeconds := contextValue("audioSeconds")
	if capability == "video" && videoSeconds <= 0 {
		videoSeconds = business
	}
	if capability == "audio" && audioSeconds <= 0 {
		audioSeconds = business
	}
	requestCount := int64(1)
	if capability != "video" && capability != "audio" && business > 0 {
		requestCount = business
	}
	imageInputs := max(0, req.ImageInputs)
	imageOutputs := max(0, req.ImageOutputs)
	if capability == "image" {
		if imageOutputs <= 0 {
			imageOutputs = business
		}
		if imageOutputs <= 0 {
			imageOutputs = 1
		}
	}
	estimatedInput := int64(0)
	if req.Context != nil {
		if value := strings.TrimSpace(req.Context["estimatedInputTokens"]); value != "" {
			if parsed, err := strconv.ParseInt(value, 10, 64); err == nil && parsed >= 0 {
				estimatedInput = parsed
			}
		}
	}
	estimatedOutput := int64(0)
	if capability != "video" && mode == billingrules.BillingModeToken {
		estimatedOutput = requestCount
	}
	usage := billingrules.ChargeUsage{
		Capability: capability, BillingMode: mode, RequestCount: requestCount,
		VideoSeconds: videoSeconds, AudioSeconds: audioSeconds,
		ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
		ReferenceVideoBilling: referenceVideoBilling,
		ImageInputs:           imageInputs, ImageOutputs: imageOutputs,
		EstimatedInputTokens: estimatedInput, EstimatedOutputTokens: estimatedOutput,
	}
	userRefBilled := capability == "video" && billingrules.ReferenceVideoBilled(referenceVideoBilling, mode, req.ReferenceVideoCount)
	costRefBilled := capability == "video" && billingrules.ReferenceVideoBilled(costReferenceVideoBilling, normalizedCostMode, req.ReferenceVideoCount)
	costFormulaTokens := int64(0)
	// 视频公式 Token 估算与用户计费模式解耦：用户侧与成本侧分别按各自参考视频开关计算公式 Token。
	if capability == "video" && videoSeconds > 0 {
		var resolution, aspectRatio string
		if req.Context != nil {
			resolution = req.Context["vquality"]
			aspectRatio = req.Context["size"]
		}
		if strings.TrimSpace(estimateModelName) == "" {
			estimateModelName = req.ModelKey
		}
		estimateTokens := func(includeRef bool) (*pricevalue.VideoTokenEstimate, error) {
			refMillis := int64(0)
			if includeRef && req.ReferenceVideoSeconds > 0 {
				refMillis = req.ReferenceVideoSeconds * 1000
			}
			return pricevalue.EstimateVideoTokenUsage(pricevalue.VideoTokenEstimateInput{
				OutputSeconds: videoSeconds, ReferenceMillis: refMillis,
				Resolution: resolution, AspectRatio: aspectRatio, ModelName: estimateModelName,
			})
		}
		if mode == billingrules.BillingModeToken {
			estimate, err := estimateTokens(userRefBilled)
			if err != nil {
				return resolvedQuoteCharge{}, err
			}
			usage.VideoFormulaTokens = estimate.FormulaTokens
			usage.VideoReservedTokens = estimate.ReservedTokens
			if costRefBilled == userRefBilled {
				costFormulaTokens = estimate.FormulaTokens
			} else {
				costEstimate, err := estimateTokens(costRefBilled)
				if err != nil {
					return resolvedQuoteCharge{}, err
				}
				costFormulaTokens = costEstimate.FormulaTokens
			}
		} else {
			includeRef := userRefBilled
			if normalizedCostMode == billingrules.BillingModeToken {
				includeRef = costRefBilled
			}
			estimate, err := estimateTokens(includeRef)
			if err != nil {
				return resolvedQuoteCharge{}, err
			}
			usage.VideoFormulaTokens = estimate.FormulaTokens
			usage.VideoReservedTokens = estimate.ReservedTokens
			costFormulaTokens = estimate.FormulaTokens
		}
	}
	charge, err := billingrules.ResolveCharge(usage)
	if err != nil {
		return resolvedQuoteCharge{}, err
	}
	return resolvedQuoteCharge{
		Charge:                   charge,
		EstimatedInputTokens:     estimatedInput,
		CostReferenceVideoBilled: costRefBilled,
		CostVideoFormulaTokens:   costFormulaTokens,
	}, nil
}

// capQuoteImageOutputs 在预授权前按渠道模型最大输出张数截断图片用量，计费数量与成本估算使用同一上限。
func capQuoteImageOutputs(charge *billingrules.ChargeResult, maxOutputs int64) {
	if charge == nil || maxOutputs <= 0 || charge.ImageOutputs <= maxOutputs {
		return
	}
	charge.ImageOutputs = maxOutputs
	charge.Quantity = maxOutputs
}

// buildQuotedCost 用统一成本规则计算报价阶段的成本数量与成本金额（独立于用户分组倍率与用户计费数量）。
func buildQuotedCost(capability, costMode string, cost pricevalue.CreditCostPricing, resolved resolvedQuoteCharge) (billingrules.CostResult, error) {
	charge := resolved.Charge
	videoFormulaTokens := resolved.CostVideoFormulaTokens
	if videoFormulaTokens <= 0 {
		videoFormulaTokens = charge.VideoFormulaTokens
	}
	usage := billingrules.CostUsage{
		Capability: capability, ReferenceVideoBilled: resolved.CostReferenceVideoBilled,
		RequestCount: charge.BusinessQuantity,
		VideoSeconds: charge.VideoSeconds, AudioSeconds: charge.AudioSeconds,
		ReferenceVideoSeconds: charge.ReferenceVideoSeconds,
		VideoFormulaTokens:    videoFormulaTokens,
		ImageInputs:           charge.ImageInputs, ImageOutputs: charge.ImageOutputs,
		TokenUsage: billingrules.TokenUsage{
			InputTokens: charge.InputTokens, OutputTokens: charge.OutputTokens,
			CachedTokens: charge.CachedTokens, CacheWriteTokens: charge.CacheWriteTokens,
			Available: true,
		},
	}
	result, err := billingrules.ComputeCost(capability, costMode, cost, usage)
	if err != nil {
		return billingrules.CostResult{}, ErrModelPriceNotConfigured
	}
	return result, nil
}
