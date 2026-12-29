package service

import (
	"fmt"
	"mfncanvas/internal/platform/kernel"

	channelsdto "mfncanvas/internal/modules/channels/dto"

	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
	"strconv"
	"strings"
)

// CostPricingReady 报告成本价档是否满足该模式必需成本配置。
func CostPricingReady(capability, billingMode string, cost pricevalue.CreditCostPricing) bool {
	return billingrules.CostPricingReady(capability, billingMode, cost)
}

// ValidateCostPricing 校验成本价档必需字段，缺必需成本不得按 0 默许。
func ValidateCostPricing(capability, billingMode string, cost pricevalue.CreditCostPricing, referenceVideoBilled bool) error {
	return billingrules.ValidateCostPricing(capability, billingMode, cost, referenceVideoBilled)
}

func ChannelModelHasActivePriceTier(channelModel channelsdto.ChannelModel) bool {
	for _, tier := range channelModel.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			return true
		}
	}
	return false
}

// ChannelModelHasConfiguredCostTier 报告渠道模型是否至少有一个启用的且必需成本完整的成本价档。
func ChannelModelHasConfiguredCostTier(channelModel channelsdto.ChannelModel) bool {
	for _, tier := range channelModel.PriceTiers {
		if tier.Enabled && CostPricingReady(channelModel.Capability, tier.BillingMode, tier.CostPricing) {
			return true
		}
	}
	return false
}

// ChannelModelSupportsPricePolicy 按双定价策略校验线路必需价格/成本：
// channel 需要有效销售价档与必需成本价档；unified 只需要必需成本价档（允许没有渠道销售价）。
func ChannelModelSupportsPricePolicy(channelModel channelsdto.ChannelModel, pricePolicy string) bool {
	switch strings.ToLower(strings.TrimSpace(pricePolicy)) {
	case "channel":
		return ChannelModelHasActivePriceTier(channelModel) && ChannelModelHasConfiguredCostTier(channelModel)
	case "unified":
		return ChannelModelHasConfiguredCostTier(channelModel)
	default:
		return false
	}
}

// channelModelPriceTierForIntent 精确规格优先、通配规格兜底。
func ChannelModelPriceTierForIntent(channelModel channelsdto.ChannelModel, intent ModelRequestIntent, specs ...CapabilitySpec) *channelsdto.ChannelModelPriceTier {
	selector := skuSelectorForIntent(intent)
	parameters := imagePriceParametersForChannel(channelModel, specs...)
	if len(parameters) == 0 {
		parameters = nil
	}
	if parameters != nil {
		selector = imagePriceSelectorForParameters(parameters, intent)
	}
	bestScore := -1
	var best *channelsdto.ChannelModelPriceTier
	for index := range channelModel.PriceTiers {
		tier := &channelModel.PriceTiers[index]
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		tierSelector := skuSelectorForTier(tier)
		if parameters != nil {
			tierSelector = channelsdto.ChannelModelPriceTierSelector(*tier)
			if ValidateImageParameterPriceSelector(parameters, tierSelector) != nil {
				continue
			}
		}
		matched, score := matchSKUSelector(tierSelector, selector)
		if !matched {
			continue
		}
		if score > bestScore {
			best, bestScore = tier, score
		}
	}
	return best
}

func ChannelModelHasCompatiblePriceTier(channelModel channelsdto.ChannelModel, intent ModelRequestIntent, specs ...CapabilitySpec) bool {
	requested := skuSelectorForIntent(intent)
	parameters := imagePriceParametersForChannel(channelModel, specs...)
	if len(parameters) == 0 {
		parameters = nil
	}
	if parameters != nil {
		requested = imagePriceSelectorForParameters(parameters, intent)
	}
	for _, tier := range channelModel.PriceTiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		compatible := true
		tierSelector := skuSelectorForTier(&tier)
		if parameters != nil {
			tierSelector = channelsdto.ChannelModelPriceTierSelector(tier)
			if ValidateImageParameterPriceSelector(parameters, tierSelector) != nil {
				continue
			}
		}
		for key, expected := range tierSelector {
			expected = strings.TrimSpace(expected)
			if expected == "" || expected == "*" {
				continue
			}
			if actual, provided := requested[key]; provided && actual != expected {
				compatible = false
				break
			}
		}
		if compatible {
			return true
		}
	}
	return false
}

// ChannelModelCostTierForIntent 按意图选择实际线路的成本价档；统一价模式不依赖该档的销售售价是否配置。
func ChannelModelCostTierForIntent(channelModel channelsdto.ChannelModel, intent ModelRequestIntent, specs ...CapabilitySpec) *channelsdto.ChannelModelPriceTier {
	selector := skuSelectorForIntent(intent)
	parameters := imagePriceParametersForChannel(channelModel, specs...)
	if len(parameters) == 0 {
		parameters = nil
	}
	if parameters != nil {
		selector = imagePriceSelectorForParameters(parameters, intent)
	}
	bestScore := -1
	var best *channelsdto.ChannelModelPriceTier
	for index := range channelModel.PriceTiers {
		tier := &channelModel.PriceTiers[index]
		if !tier.Enabled || !CostPricingReady(channelModel.Capability, tier.BillingMode, tier.CostPricing) {
			continue
		}
		tierSelector := skuSelectorForTier(tier)
		if parameters != nil {
			tierSelector = channelsdto.ChannelModelPriceTierSelector(*tier)
			if ValidateImageParameterPriceSelector(parameters, tierSelector) != nil {
				continue
			}
		}
		matched, score := matchSKUSelector(tierSelector, selector)
		if !matched {
			continue
		}
		if score > bestScore {
			best, bestScore = tier, score
		}
	}
	return best
}

// ChannelModelHasCompatibleCostTier 报告渠道模型是否存在与请求规格兼容的已配置成本价档。
func ChannelModelHasCompatibleCostTier(channelModel channelsdto.ChannelModel, intent ModelRequestIntent, specs ...CapabilitySpec) bool {
	return ChannelModelCostTierForIntent(channelModel, intent, specs...) != nil
}

func skuSelectorForIntent(intent ModelRequestIntent) map[string]string {
	selector := map[string]string{}
	if operation := strings.ToLower(strings.TrimSpace(intent.Operation)); operation != "" {
		selector["operation"] = operation
	}
	switch NormalizeCapability(intent.Capability) {
	case "video":
		// 显式声明的标准视频操作（reference_to_video / image_to_video / audio_to_video / extend / enhance / depth）直接保留；
		// 仅在未指定操作或为默认 text_to_video / 非标准占位但携带参考素材时，按输入推导为规范视频操作名。
		switch selector["operation"] {
		case "reference_to_video", "image_to_video", "audio_to_video", "extend", "enhance", "depth":
		default:
			if intent.Inputs["video"] > 0 || intent.Inputs["image"] > 2 {
				selector["operation"] = "reference_to_video"
			} else if intent.Inputs["image"] > 0 {
				selector["operation"] = "image_to_video"
			} else if intent.Inputs["audio"] > 0 {
				selector["operation"] = "audio_to_video"
			}
		}
		if count := intent.Inputs["image"]; count > 0 {
			selector["imageCount"] = strconv.Itoa(count)
		}
		if rawResolution := intent.Options["vquality"]; rawResolution != nil {
			text := strings.TrimSpace(fmt.Sprint(rawResolution))
			if value := normalizeChannelModelTierResolution(text); value != "*" {
				selector["vquality"] = value
			}
		}
		if rawSize := intent.Options["size"]; rawSize != nil {
			if value := strings.TrimSpace(fmt.Sprint(rawSize)); value != "" && !strings.EqualFold(value, "auto") && !strings.EqualFold(value, "any") {
				selector["size"] = value
			}
		}
		if seconds, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(intent.Options["videoSeconds"]))); err == nil && seconds > 0 {
			selector["videoSeconds"] = strconv.Itoa(seconds)
		}
		if audio := NormalizedScalar(intent.Options["videoGenerateAudio"]); audio == "true" || audio == "false" {
			selector["videoGenerateAudio"] = audio
		}
		if band := NormalizedScalar(intent.Options["fpsBand"]); band == "le30" || band == "le60" || band == "le120" {
			selector["fpsBand"] = band
		}
	case "image":
		for name, value := range intent.Options {
			if value != nil {
				selector[name] = fmt.Sprint(value)
			}
		}
		if intent.Inputs["image"] > 0 {
			selector["operation"] = "image_to_image"
		} else {
			selector["operation"] = "text_to_image"
		}
		rawQuality, _ := intent.Options["quality"].(string)
		rawSize, _ := intent.Options["size"].(string)
		quality := NormalizeImagePriceQuality(rawQuality, "")
		if quality != "" {
			selector["quality"] = quality
			if IsImageResolutionTier(quality) {
				selector["resolution"] = quality
			}
		}
		if resolution := ImageResolutionFromSize(rawSize); resolution != "" {
			selector["resolution"] = resolution
			if quality == "" || quality == "auto" || quality == "any" {
				selector["quality"] = resolution
			}
		}
		if quality := selector["quality"]; quality == "auto" || quality == "any" {
			delete(selector, "quality")
		}
		if value := strings.ToLower(strings.TrimSpace(rawSize)); value != "" && value != "auto" && value != "any" {
			selector["size"] = value
		}
	}
	return selector
}

func skuSelectorForTier(tier *channelsdto.ChannelModelPriceTier) map[string]string {
	if tier == nil {
		return map[string]string{}
	}
	raw := channelsdto.ChannelModelPriceTierSelector(*tier)
	if len(raw) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		if key == "vquality" {
			if normalized := normalizeChannelModelTierResolution(value); normalized != "*" {
				out[key] = normalized
			}
			continue
		}
		out[key] = value
	}
	return out
}

func tierSelectorResolution(tier channelsdto.ChannelModelPriceTier) string {
	return normalizeChannelModelTierResolution(skuSelectorForTier(&tier)["vquality"])
}

func tierSelectorVideoSeconds(tier channelsdto.ChannelModelPriceTier) int {
	raw := strings.TrimSpace(skuSelectorForTier(&tier)["videoSeconds"])
	if raw == "" {
		return 0
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds <= 0 {
		return 0
	}
	return seconds
}

func matchSKUSelector(tier map[string]string, requested map[string]string) (bool, int) {
	score := 0
	for key, expected := range tier {
		expected = strings.TrimSpace(expected)
		if expected == "" || expected == "*" {
			continue
		}
		if requested[key] != expected {
			return false, 0
		}
		score++
	}
	return true, score
}

func normalizeChannelModelTierResolution(raw string) string {
	canonical := billingrules.CanonicalVideoResolution(raw)
	if canonical == "" {
		return "*"
	}
	return strings.ToLower(canonical)
}

func imagePriceParametersForChannel(channelModel channelsdto.ChannelModel, specs ...CapabilitySpec) []protocol.ImageParameter {
	if len(specs) > 0 {
		return specs[0].ImageParameters
	}
	config, err := DecodeModelCapabilityConfig([]byte(channelModel.CapabilityConfigJSON))
	if err == nil && config != nil && config.Image != nil {
		return GenerationImageParametersToProtocol(config.Image.Parameters)
	}
	return nil
}

func imagePriceSelectorForParameters(parameters []protocol.ImageParameter, intent ModelRequestIntent) map[string]string {
	selector := map[string]string{}
	if intent.Inputs["image"] > 0 {
		selector["operation"] = "image_to_image"
	} else {
		selector["operation"] = "text_to_image"
	}
	for _, p := range parameters {
		if !p.IsEnabled() || !p.Pricing {
			continue
		}
		if raw, ok := intent.Options[p.Name]; ok && raw != nil && strings.TrimSpace(fmt.Sprint(raw)) != "" {
			selector[p.Name] = fmt.Sprint(p.CanonicalValue(imageParameterValue(p, raw)))
		}
	}
	return selector
}

func ValidateImageParameterPriceSelector(parameters []protocol.ImageParameter, selector map[string]string) error {
	allowed := map[string]protocol.ImageParameter{}
	for _, p := range parameters {
		if p.IsEnabled() && p.Pricing {
			allowed[p.Name] = p
		}
	}
	for name, value := range selector {
		if name == "operation" {
			if value != "text_to_image" && value != "image_to_image" && value != "" && value != "*" {
				return kernel.BadRequest("图片价格生成方式无效")
			}
			continue
		}
		p, ok := allowed[name]
		if !ok {
			return kernel.BadRequest("当前图片模型未声明此计价参数：" + name)
		}
		if value == "" || value == "*" {
			continue
		}
		if !p.Accepts(imageParameterValue(p, value)) {
			return kernel.BadRequest("价格档参数不在支持范围内：" + p.Label)
		}
		selector[name] = fmt.Sprint(p.CanonicalValue(imageParameterValue(p, value)))
	}
	return nil
}
