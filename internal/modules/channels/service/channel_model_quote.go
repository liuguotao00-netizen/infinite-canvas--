package service

import (
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"

	"strings"
)

// ModelRequestIntent 创作端报价与可用模型过滤。
type ModelRequestIntent struct {
	Capability string         `json:"capability"`
	Operation  string         `json:"operation,omitempty"`
	Inputs     map[string]int `json:"inputs,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
	// VideoDraft 标记视频样片创建或升成片意图，用于逻辑模型选路过滤支持 Draft 的线路与分辨率归一化。
	VideoDraft *protocol.VideoDraftRequest `json:"videoDraft,omitempty"`
	// ReferenceVideoDurationsMs 仅用于报价；真实任务按后端实测时长计费。
	ReferenceVideoDurationsMs []int64 `json:"referenceVideoDurationsMs,omitempty"`
	// AffinityKey 标记会话级渠道亲和键（优先取 promptCacheKey，其次 conversationId），用于粘性选路提升 Prompt Cache 命中率。
	AffinityKey string `json:"affinityKey,omitempty"`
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
// pricePolicy 标识售价策略来源：channel 取实际线路销售价档，unified 取逻辑模型统一售价规则；
// 统一价不向用户暴露实际供应线路与渠道模型标识，只返回冻结授权所需的逻辑模型身份与规则版本。
type ModelQuote struct {
	ImageUsage             *ImageQuote          `json:"imageUsage,omitempty"`
	ChannelID              string               `json:"channelId,omitempty"`
	ModelKey               string               `json:"modelKey,omitempty"`
	TierID                 string               `json:"tierId,omitempty"`
	PriceVersion           int64                `json:"priceVersion,omitempty"`
	PricePolicy            string               `json:"pricePolicy,omitempty"`
	LogicalModelID         string               `json:"logicalModelId,omitempty"`
	LogicalModelRevisionID string               `json:"logicalModelRevisionId,omitempty"`
	LogicalModelCode       string               `json:"logicalModelCode,omitempty"`
	BillingMode            string               `json:"billingMode"`
	Quantity               int64                `json:"quantity"`
	AmountMicrocredits     int64                `json:"amountMicrocredits"`
	Credits                float64              `json:"credits"`
	Estimated              bool                 `json:"estimated"`
	VideoTokenEstimate     *VideoTokenEstimate  `json:"videoTokenEstimate,omitempty"`
	ReferenceVideo         *QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

// ChannelModelQuoteRequest 系统渠道直连报价。
type ChannelModelQuoteRequest struct {
	ChannelID string             `json:"channelId"`
	ModelKey  string             `json:"modelKey"`
	Intent    ModelRequestIntent `json:"intent"`
}

const maxQuoteReferenceVideoMillis int64 = 3_600_000

func ValidateQuoteIntent(intent ModelRequestIntent) error {
	switch strings.ToLower(strings.TrimSpace(intent.Capability)) {
	case "text", "image", "video", "audio":
	default:
		return kernel.BadRequest("报价请求缺少有效的模型能力类型")
	}
	for _, count := range intent.Inputs {
		if count < 0 || count > 128 {
			return kernel.BadRequest("报价参考素材数量必须为 0 到 128 的整数")
		}
	}
	if durations := intent.ReferenceVideoDurationsMs; len(durations) > 0 {
		videoCount := 0
		if intent.Inputs != nil {
			videoCount = intent.Inputs["video"]
		}
		if len(durations) != videoCount {
			return kernel.BadRequest("参考视频时长数量必须与参考视频数量一致")
		}
		for _, duration := range durations {
			if duration <= 0 || duration > maxQuoteReferenceVideoMillis {
				return kernel.BadRequest("参考视频时长必须为 1 毫秒到 1 小时之间的整数")
			}
		}
	}
	return nil
}

func RouteMatchesCapability(modelCapability, want string) bool {
	got := strings.ToLower(strings.TrimSpace(modelCapability))
	want = strings.ToLower(strings.TrimSpace(want))
	return want == "" || got == "" || got == "workflow" || got == want
}
