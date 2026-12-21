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
	AmountMicrocredits       int64
	ImageInputImages         int64
	ImageMaxOutputImages     int64
	VideoFormulaTokens       int64
	ReservedHoldMicrocredits int64
}

// deriveChannelPriceQuoteRequest 从准入配置与意图推导报价用量，报价路径共用同一套档位/用量字段。
func deriveChannelPriceQuoteRequest(req QuotePriceRequest) ModelPriceQuoteRequest {
	capability := strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	billInput := generationInputForBilling(req.AdmittedConfig)
	quoteCtx := buildBillingQuoteContext(billInput)
	if req.Intent.Options != nil {
		if text := strings.TrimSpace(channelssvc.StringifyCatalogValue(req.Intent.Options["estimatedInputTokens"])); text != "" {
			quoteCtx["estimatedInputTokens"] = text
		}
	}
	qty := requestedBillingQuantity(capability, billInput, quoteCtx)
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
	return modelQuoteFromQuotedPrice(quoted, req.Intent), nil
}

func referenceVideoSecondsFromIntent(intent channelssvc.ModelRequestIntent) int64 {
	if len(intent.ReferenceVideoDurationsMs) > 0 {
		var total int64
		for _, ms := range intent.ReferenceVideoDurationsMs {
			if ms > 0 {
				total += (ms + 999) / 1000
			}
		}
		return total
	}
	if intent.Options == nil {
		return 0
	}
	return positiveIntentInt64(intent.Options["referenceVideoSeconds"])
}

func modelQuoteFromQuotedPrice(quoted *ModelPriceQuoteResult, intent channelssvc.ModelRequestIntent) *channelssvc.ModelQuote {
	if quoted == nil {
		return &channelssvc.ModelQuote{}
	}
	quote := &channelssvc.ModelQuote{
		BillingMode: quoted.BillingMode, Quantity: quoted.Quantity,
		AmountMicrocredits: quoted.AmountMicrocredits,
		Credits:            microToCredits(quoted.AmountMicrocredits),
		Estimated:          quoted.BillingMode == billingModeToken || quoted.BillingMode == billingrules.Mode,
	}
	if quoted.BillingMode == billingrules.Mode {
		quote.ImageUsage = &channelssvc.ImageQuote{InputImages: quoted.ImageInputImages, MaxOutputImages: quoted.ImageMaxOutputImages}
	}
	if strings.EqualFold(intent.Capability, "video") && quoted.BillingMode == billingModeToken {
		quote.VideoTokenEstimate = &channelssvc.VideoTokenEstimate{
			FormulaTokens: quoted.VideoFormulaTokens, ReservedTokens: quoted.ReservedHoldMicrocredits, OutputSeconds: quoted.Quantity,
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
	refSeconds := float64(referenceVideoSecondsFromIntent(intent))
	estimated := len(intent.ReferenceVideoDurationsMs) == 0 && refSeconds <= 0
	if estimated {
		refSeconds = 15 * float64(count)
	}
	billedSeconds := int64(refSeconds)
	if billedSeconds < 0 {
		billedSeconds = 0
	}
	generated := quoted.Quantity
	if quoted.BillingMode == billingModePerSecond && billedSeconds > 0 && generated > billedSeconds {
		generated -= billedSeconds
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
