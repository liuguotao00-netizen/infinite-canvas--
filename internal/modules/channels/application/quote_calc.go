package application

import (
	"errors"
	"strconv"
	"strings"

	"gorm.io/gorm"

	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/billingrules"
)

// ErrModelPriceNotConfigured 由计费适配层映射为渠道价格未配置错误。
var ErrModelPriceNotConfigured = errors.New("模型价格未配置")

// ModelPriceQuoteRequest 是渠道报价调用计费定价的窄入参。
type ModelPriceQuoteRequest struct {
	UserID                string
	ModelKey              string
	ChannelID             string
	PriceTierID           string
	LogicalModelID        string
	PricePolicy           string
	Quantity              int64
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
}

// ModelPriceQuoteResult 是计费定价返回的窄结果投影。
type ModelPriceQuoteResult struct {
	BillingMode              string
	Quantity                 int64
	BusinessQuantity         int64
	AmountMicrocredits       int64
	ImageInputImages         int64
	ImageMaxOutputImages     int64
	VideoFormulaTokens       int64
	VideoReservedTokens      int64
	ReservedHoldMicrocredits int64
	ReferenceVideoBilled     bool
	TierID                   string
	PriceVersion             int64
	PricePolicy              string
}

// deriveChannelPriceQuoteRequest 从准入配置与意图推导报价用量，报价路径共用同一套档位/用量字段。
func deriveChannelPriceQuoteRequest(req QuotePriceRequest) ModelPriceQuoteRequest {
	capability := strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	billInput := generationInputForBilling(req.AdmittedConfig)
	quoteCtx := billingrules.BuildBillingQuoteContext(billInput)
	if req.Intent.Options != nil {
		if text := strings.TrimSpace(channelssvc.StringifyCatalogValue(req.Intent.Options["estimatedInputTokens"])); text != "" {
			quoteCtx["estimatedInputTokens"] = text
		}
	}
	qty := billingrules.RequestedBusinessQuantity(capability, billInput, quoteCtx)
	imageInputs := int64(0)
	refCount := int64(0)
	if req.Intent.Inputs != nil {
		imageInputs = int64(req.Intent.Inputs["image"])
		refCount = int64(req.Intent.Inputs["video"])
	}
	imageOutputs := int64(0)
	if capability == "image" {
		imageOutputs = qty
		if imageOutputs <= 0 {
			imageOutputs = 1
		}
	}
	return ModelPriceQuoteRequest{
		UserID: req.UserID, ModelKey: req.ModelKey, ChannelID: req.ChannelID, PriceTierID: req.PriceTierID,
		LogicalModelID: req.LogicalModelID, PricePolicy: req.PricePolicy,
		Quantity: qty, Context: quoteCtx, ImageInputs: imageInputs, ImageOutputs: imageOutputs,
		ReferenceVideoCount: refCount, ReferenceVideoSeconds: referenceVideoSecondsFromIntent(req.Intent),
	}
}

// QuoteChannelPrice 按实际价档与用户分组倍率计算渠道模型报价（不预留积分）。
func (svc Service) QuoteChannelPrice(store *gorm.DB, req QuotePriceRequest) (*channelssvc.ModelQuote, error) {
	if svc.deps.QuoteModelPrice == nil {
		return nil, errors.New("模型报价能力未配置")
	}
	quoted, err := svc.deps.QuoteModelPrice(store, deriveChannelPriceQuoteRequest(req))
	if err != nil {
		if errors.Is(err, ErrModelPriceNotConfigured) {
			return nil, channelssvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		return nil, err
	}
	return modelQuoteFromQuotedPrice(quoted, req), nil
}

func referenceVideoSecondsFromIntent(intent channelssvc.ModelRequestIntent) int64 {
	if len(intent.ReferenceVideoDurationsMs) > 0 {
		var total int64
		for _, ms := range intent.ReferenceVideoDurationsMs {
			if ms > 0 {
				total += billingrules.MillisToCeilSeconds(ms)
			}
		}
		return total
	}
	if intent.Options == nil {
		return 0
	}
	return positiveIntentInt64(intent.Options["referenceVideoSeconds"])
}

func modelQuoteFromQuotedPrice(quoted *ModelPriceQuoteResult, req QuotePriceRequest) *channelssvc.ModelQuote {
	intent := req.Intent
	if quoted == nil {
		return &channelssvc.ModelQuote{ChannelID: req.ChannelID, ModelKey: req.ModelKey, TierID: req.PriceTierID}
	}
	tierID := quoted.TierID
	if strings.TrimSpace(tierID) == "" {
		tierID = req.PriceTierID
	}
	pricePolicy := strings.TrimSpace(quoted.PricePolicy)
	if pricePolicy == "" {
		pricePolicy = "channel"
	}
	quote := &channelssvc.ModelQuote{
		ChannelID: req.ChannelID, ModelKey: req.ModelKey, TierID: tierID, PriceVersion: quoted.PriceVersion,
		PricePolicy: pricePolicy, LogicalModelID: strings.TrimSpace(req.LogicalModelID),
		BillingMode: quoted.BillingMode, Quantity: quoted.Quantity,
		AmountMicrocredits: quoted.AmountMicrocredits,
		Credits:            microToCredits(quoted.AmountMicrocredits),
		Estimated:          quoted.BillingMode == billingModeToken || quoted.BillingMode == billingrules.Mode,
	}
	if quoted.PricePolicy == "unified" {
		// 统一价不向用户暴露实际供应线路与渠道模型标识（授权以逻辑模型及版本范围冻结）。
		quote.ChannelID, quote.ModelKey, quote.TierID = "", "", ""
	}
	if quoted.BillingMode == billingrules.Mode {
		quote.ImageUsage = &channelssvc.ImageQuote{InputImages: quoted.ImageInputImages, MaxOutputImages: quoted.ImageMaxOutputImages}
	}
	if strings.EqualFold(intent.Capability, "video") && quoted.BillingMode == billingModeToken {
		businessQuantity := quoted.BusinessQuantity
		if businessQuantity <= 0 {
			businessQuantity = quoted.Quantity
		}
		quote.VideoTokenEstimate = &channelssvc.VideoTokenEstimate{
			FormulaTokens: quoted.VideoFormulaTokens, ReservedTokens: quoted.VideoReservedTokens, OutputSeconds: businessQuantity,
		}
		quote.Estimated = true
	}
	if ref := quoteReferenceVideoFromIntent(quoted, intent); ref != nil {
		quote.ReferenceVideo = ref
		if ref.Estimated {
			quote.Estimated = true
		}
	}
	return quote
}

func quoteReferenceVideoFromIntent(quoted *ModelPriceQuoteResult, intent channelssvc.ModelRequestIntent) *channelssvc.QuoteReferenceVideo {
	if quoted == nil || !strings.EqualFold(intent.Capability, "video") {
		return nil
	}
	count := 0
	if intent.Inputs != nil {
		count = intent.Inputs["video"]
	}
	if count <= 0 {
		return nil
	}
	if quoted.BillingMode != billingModePerSecond && quoted.BillingMode != billingModeToken {
		return nil
	}
	generated := quoted.BusinessQuantity
	if generated <= 0 && quoted.BillingMode != billingModeToken {
		generated = quoted.Quantity
	}
	if !quoted.ReferenceVideoBilled {
		return &channelssvc.QuoteReferenceVideo{
			Count: count, Billed: false, GeneratedSeconds: generated,
			ReferenceSeconds: 0, BilledSeconds: 0, Estimated: false,
		}
	}
	refSeconds := float64(referenceVideoSecondsFromIntent(intent))
	estimated := len(intent.ReferenceVideoDurationsMs) == 0 && refSeconds <= 0
	if estimated {
		refSeconds = 15 * float64(count)
	}
	billedSeconds := int64(refSeconds)
	if billedSeconds < 0 {
		billedSeconds = 0
	}
	return &channelssvc.QuoteReferenceVideo{
		Count: count, Billed: billedSeconds > 0, GeneratedSeconds: generated,
		ReferenceSeconds: refSeconds, BilledSeconds: billedSeconds, Estimated: estimated,
	}
}

func positiveIntentInt64(value any) int64 {
	switch typed := value.(type) {
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err == nil && n > 0 {
			return n
		}
	case float64:
		if typed > 0 {
			return int64(typed)
		}
	case int:
		if typed > 0 {
			return int64(typed)
		}
	}
	return 0
}
