package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"mfncanvas/internal/shared/billingrules"
	"strconv"
)

func SupportsLogicalModelTokenBilling(capability string, enabledRouteProtocols []string) bool {
	if capability == "text" {
		return true
	}
	if capability != "video" || len(enabledRouteProtocols) == 0 {
		return false
	}
	for _, protocol := range enabledRouteProtocols {
		if !SupportsTokenBilling(capability, protocol) {
			return false
		}
	}
	return true
}

func DefaultMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func ChannelModelDefaultOptions(channelModel channelsdto.ChannelModel, spec CapabilitySpec, config *ModelCapabilityConfig) (map[string]any, error) {
	defaults := make(map[string]any)
	if spec.Capability == "image" && spec.ImageParameters != nil {
		return NormalizeLogicalDefaults(spec, imageParameterDefaults(spec.ImageParameters))
	}
	switch spec.Capability {
	case "image":
		if config != nil && config.Image != nil {
			image := config.Image
			defaults["size"] = image.Size.Default
			if image.Quality.Supported {
				defaults["quality"] = image.Quality.Default
			}
			if image.TransparentBackground.Supported {
				defaults["transparentBackground"] = image.TransparentBackground.Default
			}
		}
	case "video":
		if config != nil && config.Video != nil {
			video := config.Video
			defaults["videoSeconds"] = video.Duration.Default
			defaults["vquality"] = normalizeChannelModelTierResolution(video.DefaultResolution)
			if len(video.Ratios) > 0 {
				defaults["size"] = video.DefaultRatio
			}
			if video.GenerateAudio.Supported {
				defaults["videoGenerateAudio"] = video.GenerateAudio.Default
			}
			if video.Watermark.Supported {
				defaults["videoWatermark"] = video.Watermark.Default
			}
			if video.PromptExtend.Supported {
				defaults["videoPromptExtend"] = video.PromptExtend.Default
			}
			if video.CameraFixed.Supported {
				defaults["videoCameraFixed"] = video.CameraFixed.Default
			}
			if video.ReturnLastFrame.Supported {
				defaults["videoReturnLastFrame"] = video.ReturnLastFrame.Default
			}
			if video.OutputFormat != nil && video.OutputFormat.Supported && video.OutputFormat.Default != "" {
				defaults["videoOutputFormat"] = video.OutputFormat.Default
			}
		}
	}
	// 当渠道默认规格没有价格档时，优先选择第一个可结算档，确保初始选择可直接生成。
	if spec.Capability == "video" && ChannelModelPriceTierForIntent(channelModel, ModelRequestIntent{Capability: "video", Options: defaults}) == nil {
		for _, tier := range channelModel.PriceTiers {
			if !tier.Enabled || !tier.PriceConfigured {
				continue
			}
			if res := tierSelectorResolution(tier); res != "" && res != "*" {
				defaults["vquality"] = res
			}
			if seconds := tierSelectorVideoSeconds(tier); seconds > 0 {
				defaults["videoSeconds"] = seconds
			}
			break
		}
	}
	return NormalizeLogicalDefaults(spec, defaults)
}

func computeModelPriceDisplay(model channelsdto.LogicalModel, priceTiers []PublicLogicalModelPriceTier) (string, *int64, string) {
	if model.PricePolicy == "unified" {
		return computeUnifiedPriceDisplay(model)
	}
	for _, tier := range priceTiers {
		if tier.BillingMode == billingrules.Mode {
			return "provider", nil, "按图片用量计费"
		}
	}
	if len(priceTiers) == 0 {
		return "provider", nil, "未配置"
	}
	if len(priceTiers) == 1 {
		price := getTierDisplayPrice(priceTiers[0])
		if price > 0 {
			return "provider", &price, ""
		}
	}
	return "provider", nil, "按渠道规格计费"
}

func computeUnifiedPriceDisplay(model channelsdto.LogicalModel) (string, *int64, string) {
	if model.BillingMode == billingrules.Mode {
		return "unified", nil, "按图片用量计费"
	}
	if (model.BillingMode == "fixed_request" || model.BillingMode == "per_second") && model.UnitPriceMicrocredits > 0 {
		price := model.UnitPriceMicrocredits
		label := strconv.FormatFloat(float64(price)/1_000_000, 'f', -1, 64) + " 积分"
		if model.BillingMode == "per_second" {
			return "unified", &price, label + "/秒"
		}
		return "unified", &price, label
	}
	if model.BillingMode == "token" {
		if model.InputPriceMicrocredits > 0 || model.OutputPriceMicrocredits > 0 {
			return "unified", nil, "按 Token"
		}
	}
	return "unified", nil, "未配置"
}

// getTierDisplayPrice 获取价格档的展示价格
func getTierDisplayPrice(tier PublicLogicalModelPriceTier) int64 {
	if tier.BillingMode == "fixed_request" || tier.BillingMode == "per_second" {
		return tier.UnitPriceMicrocredits
	}
	// Token 计费返回输出价格（如果有）
	if tier.OutputTokenPriceMicrocredits > 0 {
		return tier.OutputTokenPriceMicrocredits
	}
	if tier.InputTokenPriceMicrocredits > 0 {
		return tier.InputTokenPriceMicrocredits
	}
	return 0
}
