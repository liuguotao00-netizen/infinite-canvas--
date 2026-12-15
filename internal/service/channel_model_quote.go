package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// ModelRequestIntent 创作端报价与可用模型过滤。
type ModelRequestIntent struct {
	Capability string         `json:"capability"`
	Operation  string         `json:"operation,omitempty"`
	Inputs     map[string]int `json:"inputs,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
	// ReferenceVideoDurationsMs 仅用于报价；真实任务按后端实测时长计费。
	ReferenceVideoDurationsMs []int64 `json:"referenceVideoDurationsMs,omitempty"`
}

// ImageQuote 图片用量计费的预估构成。
type ImageQuote struct {
	InputImages     int64 `json:"inputImages"`
	MaxOutputImages int64 `json:"maxOutputImages"`
}

// VideoTokenEstimate 视频 Token 预估构成。
type VideoTokenEstimate struct {
	FormulaTokens              int64   `json:"formulaTokens"`
	ReservedTokens             int64   `json:"reservedTokens"`
	OutputSeconds              int64   `json:"outputSeconds"`
	ReferenceSeconds           float64 `json:"referenceSeconds"`
	ReferenceDurationEstimated bool    `json:"referenceDurationEstimated"`
}

// QuoteReferenceVideo 挂参考视频时的报价构成。
type QuoteReferenceVideo struct {
	Count            int     `json:"count"`
	Billed           bool    `json:"billed"`
	GeneratedSeconds int64   `json:"generatedSeconds"`
	ReferenceSeconds float64 `json:"referenceSeconds"`
	BilledSeconds    int64   `json:"billedSeconds"`
	Estimated        bool    `json:"estimated"`
}

// ModelQuote 当前参数命中的渠道模型报价。
type ModelQuote struct {
	ImageUsage         *ImageQuote          `json:"imageUsage,omitempty"`
	BillingMode        string               `json:"billingMode"`
	Quantity           int64                `json:"quantity"`
	AmountMicrocredits int64                `json:"amountMicrocredits"`
	Credits            float64              `json:"credits"`
	Estimated          bool                 `json:"estimated"`
	VideoTokenEstimate *VideoTokenEstimate  `json:"videoTokenEstimate,omitempty"`
	ReferenceVideo     *QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

// LogicalModelQuote 历史类型名，等同 ModelQuote（前端仍可能读这个 JSON 形状）。
type LogicalModelQuote = ModelQuote

// ChannelModelQuoteRequest 系统渠道直连报价。
type ChannelModelQuoteRequest struct {
	ChannelID string             `json:"channelId"`
	ModelKey  string             `json:"modelKey"`
	Intent    ModelRequestIntent `json:"intent"`
}

const maxQuoteReferenceVideoMillis int64 = 3_600_000

// QuoteChannelModel 用与任务相同的价档选择给系统渠道模型报价，不预留积分。
func QuoteChannelModel(userID string, req ChannelModelQuoteRequest) (*ModelQuote, error) {
	req.ChannelID = strings.TrimSpace(req.ChannelID)
	req.ModelKey = strings.TrimSpace(req.ModelKey)
	if req.ChannelID == "" || req.ModelKey == "" {
		return nil, BadAuthRequest("报价必须指定系统渠道和模型")
	}
	if err := validateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	_, actor, err := quoteActor(userID)
	if err != nil {
		return nil, err
	}
	if err := RequireAuthUserChannelAccess(actor, req.ChannelID); err != nil {
		return nil, err
	}
	row, found, err := repository.GetChannelModel(req.ChannelID, req.ModelKey)
	if err != nil {
		return nil, err
	}
	if !found || !row.Enabled {
		return nil, BadAuthRequest("指定的模型不存在")
	}
	if !routeMatchesCapability(row.Capability, req.Intent.Capability) {
		return nil, BadAuthRequest("模型能力与报价请求不匹配")
	}
	input := quoteInput(req.Intent, req.ModelKey)
	config, _ := input["config"].(map[string]any)
	config["channelId"] = req.ChannelID
	input, err = resolveSystemChannelModelSelection(actor, input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	input["mode"] = strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	if operation := strings.TrimSpace(req.Intent.Operation); operation != "" {
		input["operation"] = operation
	}
	if err := ValidateTaskCapability(input); err != nil {
		return nil, err
	}
	config, _ = input["config"].(map[string]any)
	admittedIntent := ModelRequestIntentFromTaskInput(input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if admittedIntent.Capability == "" {
		admittedIntent.Capability = req.Intent.Capability
	}
	admittedIntent.Inputs = req.Intent.Inputs
	admittedIntent.ReferenceVideoDurationsMs = req.Intent.ReferenceVideoDurationsMs
	quoteReq := quoteRequestFromAdmittedConfig(userID, admittedIntent, config)
	quoteReq.ModelKey = row.ModelKey
	quoteReq.ChannelID = row.ChannelID
	quoteReq.PriceTierID = taskConfigString(config, "priceTierId")
	if err := requireVideoQuoteQuantity(admittedIntent, quoteReq); err != nil {
		return nil, err
	}
	quoted, err := QuoteModelPrice(quoteReq)
	if err != nil {
		if IsBillingPriceError(err) {
			return nil, ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		return nil, err
	}
	return modelQuoteFromPrice(quoted, admittedIntent), nil
}

func quoteActor(userID string) (model.User, model.AuthUser, error) {
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return model.User{}, model.AuthUser{}, err
	}
	if !ok {
		return model.User{}, model.AuthUser{}, BadAuthRequest("用户不存在")
	}
	return user, model.PublicUser(user), nil
}

func validateQuoteIntent(intent ModelRequestIntent) error {
	switch strings.ToLower(strings.TrimSpace(intent.Capability)) {
	case "text", "image", "video", "audio":
	default:
		return BadAuthRequest("报价请求缺少有效的模型能力类型")
	}
	for _, count := range intent.Inputs {
		if count < 0 || count > 128 {
			return BadAuthRequest("报价参考素材数量必须为 0 到 128 的整数")
		}
	}
	if durations := intent.ReferenceVideoDurationsMs; len(durations) > 0 {
		videoCount := 0
		if intent.Inputs != nil {
			videoCount = intent.Inputs["video"]
		}
		if len(durations) != videoCount {
			return BadAuthRequest("参考视频时长数量必须与参考视频数量一致")
		}
		for _, duration := range durations {
			if duration <= 0 || duration > maxQuoteReferenceVideoMillis {
				return BadAuthRequest("参考视频时长必须为 1 毫秒到 1 小时之间的整数")
			}
		}
	}
	return nil
}

func requireVideoQuoteQuantity(intent ModelRequestIntent, req QuoteRequest) error {
	if strings.EqualFold(intent.Capability, "video") && req.Quantity <= 0 {
		return BadAuthRequest("缺少视频时长（seconds）")
	}
	return nil
}

func quoteRequestFromAdmittedConfig(userID string, intent ModelRequestIntent, admittedConfig map[string]any) QuoteRequest {
	capability := strings.ToLower(strings.TrimSpace(intent.Capability))
	billInput := generationInputForBilling(map[string]any{"config": admittedConfig})
	ctx := BuildBillingQuoteContext(capability, billInput)
	if intent.Options != nil {
		if text := strings.TrimSpace(stringifyCatalogValue(intent.Options["estimatedInputTokens"])); text != "" {
			ctx["estimatedInputTokens"] = text
		}
	}
	qty := RequestedBillingQuantity(capability, billInput, ctx)
	imageInputs := int64(0)
	refCount := int64(0)
	if intent.Inputs != nil {
		imageInputs = int64(intent.Inputs["image"])
		refCount = int64(intent.Inputs["video"])
	}
	imageOutputs := int64(0)
	if capability == "image" {
		imageOutputs = qty
		if imageOutputs <= 0 {
			imageOutputs = 1
		}
	}
	return QuoteRequest{
		UserID:                userID,
		Quantity:              qty,
		Resolution:            billingResolutionLabel(capability, ctx),
		Context:               ctx,
		ImageInputs:           imageInputs,
		ImageOutputs:          imageOutputs,
		ReferenceVideoCount:   refCount,
		ReferenceVideoSeconds: referenceVideoSecondsFromIntent(intent),
	}
}

func referenceVideoSecondsFromIntent(intent ModelRequestIntent) int64 {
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
	return parsePositiveInt64(intent.Options["referenceVideoSeconds"])
}

func modelQuoteFromPrice(quoted *QuotedPrice, intent ModelRequestIntent) *ModelQuote {
	if quoted == nil {
		return &ModelQuote{}
	}
	quote := &ModelQuote{
		BillingMode:        quoted.BillingMode,
		Quantity:           quoted.Quantity,
		AmountMicrocredits: quoted.AmountMicrocredits,
		Credits:            model.MicroToCredits(quoted.AmountMicrocredits),
		Estimated:          quoted.BillingMode == model.BillingModeToken || quoted.BillingMode == model.BillingModeImageUsage,
	}
	if quoted.BillingMode == model.BillingModeImageUsage {
		quote.ImageUsage = &ImageQuote{InputImages: quoted.ImageInputImages, MaxOutputImages: quoted.ImageMaxOutputImages}
	}
	if strings.EqualFold(intent.Capability, "video") && quoted.BillingMode == model.BillingModeToken {
		quote.VideoTokenEstimate = &VideoTokenEstimate{
			FormulaTokens:  quoted.VideoFormulaTokens,
			ReservedTokens: quoted.ReservedHoldMicrocredits,
			OutputSeconds:  quoted.Quantity,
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

func quoteReferenceVideoFromIntent(quoted *QuotedPrice, intent ModelRequestIntent) *QuoteReferenceVideo {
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
	if quoted.BillingMode != model.BillingModePerSecond && quoted.BillingMode != model.BillingModeToken {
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
	if quoted.BillingMode == model.BillingModePerSecond && billedSeconds > 0 && generated > billedSeconds {
		generated -= billedSeconds
	}
	return &QuoteReferenceVideo{
		Count: count, Billed: billedSeconds > 0, GeneratedSeconds: generated,
		ReferenceSeconds: refSeconds, BilledSeconds: billedSeconds, Estimated: estimated,
	}
}

func routeMatchesCapability(modelCapability, want string) bool {
	got := strings.ToLower(strings.TrimSpace(modelCapability))
	want = strings.ToLower(strings.TrimSpace(want))
	return want == "" || got == "" || got == "workflow" || got == want
}

func channelAccessDenied(err error) bool {
	var denied storageCapacityError
	return errors.As(err, &denied) && denied.Code() == "channel_not_allowed"
}
