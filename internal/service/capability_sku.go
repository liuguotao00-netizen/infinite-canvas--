package service

import (
	"fmt"
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

func channelModelHasActivePriceTier(channelModel model.ChannelModel) bool {
	for _, tier := range channelModel.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			return true
		}
	}
	return false
}

// channelModelPriceTierForIntent 精确规格优先、通配规格兜底。
func channelModelPriceTierForIntent(channelModel model.ChannelModel, intent ModelRequestIntent, specs ...CapabilitySpec) *model.ChannelModelPriceTier {
	selector := skuSelectorForIntent(intent)
	parameters := imagePriceParametersForChannel(channelModel, specs...)
	if parameters != nil {
		selector = imagePriceSelectorForParameters(parameters, intent)
	}
	bestScore := -1
	var best *model.ChannelModelPriceTier
	for index := range channelModel.PriceTiers {
		tier := &channelModel.PriceTiers[index]
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		tierSelector := skuSelectorForTier(*tier)
		if parameters != nil {
			tierSelector = model.DecodeSKUSelector(tier.SelectorJSON)
			if validateImageParameterPriceSelector(parameters, tierSelector) != nil {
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

func channelModelHasCompatiblePriceTier(channelModel model.ChannelModel, intent ModelRequestIntent, specs ...CapabilitySpec) bool {
	requested := skuSelectorForIntent(intent)
	parameters := imagePriceParametersForChannel(channelModel, specs...)
	if parameters != nil {
		requested = imagePriceSelectorForParameters(parameters, intent)
	}
	for _, tier := range channelModel.PriceTiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		compatible := true
		tierSelector := skuSelectorForTier(tier)
		if parameters != nil {
			tierSelector = model.DecodeSKUSelector(tier.SelectorJSON)
			if validateImageParameterPriceSelector(parameters, tierSelector) != nil {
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

func skuSelectorForIntent(intent ModelRequestIntent) map[string]string {
	selector := map[string]string{}
	if operation := strings.ToLower(strings.TrimSpace(intent.Operation)); operation != "" {
		selector["operation"] = operation
	}
	switch normalizeCapability(intent.Capability) {
	case "video":
		// 画质增强 / 深度处理保留自身 operation。IC 能力类型没有 Processing 分支，这里只认操作名。
		if selector["operation"] != "enhance" && selector["operation"] != "depth" {
			if intent.Inputs["video"] > 0 {
				selector["operation"] = "video_to_video"
			} else if intent.Inputs["image"] > 0 {
				selector["operation"] = "image_to_video"
			}
		}
		if count := intent.Inputs["image"]; count > 0 {
			selector["imageCount"] = strconv.Itoa(count)
		}
		rawResolution := intent.Options["vquality"]
		if rawResolution == nil {
			rawResolution = intent.Options["resolution"]
		}
		if rawResolution != nil {
			text := strings.TrimSpace(fmt.Sprint(rawResolution))
			if value := normalizeChannelModelTierResolution(text); value != "*" {
				selector["vquality"] = value
			}
			// 图片档位名（2k/4k）在价档里仍可能写在 resolution 上。
			if isImageResolutionTier(text) {
				selector["resolution"] = strings.ToLower(text)
			}
		}
		rawRatio := intent.Options["ratio"]
		if rawRatio == nil {
			rawRatio = intent.Options["size"]
		}
		if rawRatio != nil {
			if value := strings.TrimSpace(fmt.Sprint(rawRatio)); value != "" && !strings.EqualFold(value, "auto") && !strings.EqualFold(value, "any") {
				selector["ratio"] = value
			}
		}
		if seconds, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(intent.Options["videoSeconds"]))); err == nil && seconds > 0 {
			selector["videoSeconds"] = strconv.Itoa(seconds)
		}
		if audio := normalizedScalar(intent.Options["videoGenerateAudio"]); audio == "true" || audio == "false" {
			selector["videoGenerateAudio"] = audio
		}
		if band := normalizedScalar(intent.Options["fpsBand"]); band == "le30" || band == "le60" || band == "le120" {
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
		quality := normalizeImagePriceQuality(rawQuality, "")
		if quality != "" {
			selector["quality"] = quality
			if isImageResolutionTier(quality) {
				selector["resolution"] = quality
			}
		}
		if resolution := imageResolutionFromSize(rawSize); resolution != "" {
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

func imageResolutionTierForSize(width, height int64) string {
	pixels := width * height
	switch {
	case pixels <= 2_000_000:
		return "1k"
	case pixels <= 5_000_000:
		return "2k"
	case pixels <= 8_294_400:
		return "4k"
	default:
		return ""
	}
}

func normalizeImagePriceQuality(rawQuality string, rawSize string) string {
	quality := strings.ToLower(strings.TrimSpace(rawQuality))
	if quality != "" && quality != "auto" && quality != "any" {
		return quality
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(rawSize)), "x")
	if len(parts) != 2 {
		return ""
	}
	width, widthErr := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	height, heightErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 || width > (1<<32)/height {
		return ""
	}
	return imageResolutionTierForSize(width, height)
}

func imageResolutionFromSize(rawSize string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(rawSize)), "x")
	if len(parts) != 2 {
		return ""
	}
	width, widthErr := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	height, heightErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 || width > (1<<32)/height {
		return ""
	}
	return imageResolutionTierForSize(width, height)
}

func isImageResolutionTier(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1k", "2k", "4k":
		return true
	default:
		return false
	}
}

func skuSelectorForTier(tier model.ChannelModelPriceTier) map[string]string {
	selector := model.DecodeSKUSelector(tier.SelectorJSON)
	if quality := strings.ToLower(strings.TrimSpace(selector["quality"])); isImageResolutionTier(quality) && strings.TrimSpace(selector["resolution"]) == "" {
		selector["resolution"] = quality
		delete(selector, "quality")
	}
	return selector
}

func matchSKUSelector(tier map[string]string, requested map[string]string) (bool, int) {
	score := 0
	for key, expected := range tier {
		expected = strings.TrimSpace(expected)
		if expected == "" || expected == "*" {
			continue
		}
		actual := requested[key]
		if skuSelectorValueMatches(key, expected, actual) {
			score++
			continue
		}
		alias := aliasedSKUSelectorValue(requested, key, expected)
		if alias != "" && alias != actual && skuSelectorValueMatches(key, expected, alias) {
			score++
			continue
		}
		return false, 0
	}
	return true, score
}

func skuSelectorValueMatches(key, expected, actual string) bool {
	actual = strings.TrimSpace(actual)
	if actual == "" {
		return false
	}
	if actual == expected {
		return true
	}
	if key != "vquality" && key != "resolution" {
		return false
	}
	if isImageResolutionTier(expected) || isImageResolutionTier(actual) {
		return strings.EqualFold(actual, expected)
	}
	left := normalizeChannelModelTierResolution(expected)
	right := normalizeChannelModelTierResolution(actual)
	return left != "*" && left == right
}

func aliasedSKUSelectorValue(requested map[string]string, key, expected string) string {
	switch key {
	case "vquality":
		if isImageResolutionTier(expected) || isImageResolutionTier(requested["resolution"]) {
			return ""
		}
		return requested["resolution"]
	case "resolution":
		if isImageResolutionTier(expected) || isImageResolutionTier(requested["vquality"]) {
			return ""
		}
		return requested["vquality"]
	case "ratio":
		return requested["size"]
	case "size":
		return requested["ratio"]
	default:
		return ""
	}
}

func normalizeChannelModelTierResolution(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "*"
	}
	switch value {
	case "*", "any", "auto":
		return "*"
	case "low", "480", "480p":
		return "480p"
	case "720", "720p":
		return "720p"
	case "1080", "1080p":
		return "1080p"
	case "2k", "1440", "1440p":
		return "1440p"
	case "4k", "2160", "2160p":
		return "2160p"
	default:
		pixels := strings.TrimSuffix(value, "p")
		if numeric, err := strconv.Atoi(pixels); err == nil && numeric > 0 {
			return strconv.Itoa(numeric) + "p"
		}
		return value
	}
}

func imagePriceParametersForChannel(channelModel model.ChannelModel, specs ...CapabilitySpec) []protocol.ImageParameter {
	if len(specs) > 0 {
		return specs[0].ImageParameters
	}
	config, err := generation.DecodeModelCapabilityConfig([]byte(channelModel.CapabilityConfigJSON))
	if err == nil && config != nil && config.Image != nil {
		return generationImageParametersToProtocol(config.Image.Parameters)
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

func validateImageParameterPriceSelector(parameters []protocol.ImageParameter, selector map[string]string) error {
	allowed := map[string]protocol.ImageParameter{}
	for _, p := range parameters {
		if p.IsEnabled() && p.Pricing {
			allowed[p.Name] = p
		}
	}
	for name, value := range selector {
		if name == "operation" {
			if value != "text_to_image" && value != "image_to_image" && value != "" && value != "*" {
				return BadAuthRequest("图片价格生成方式无效")
			}
			continue
		}
		p, ok := allowed[name]
		if !ok {
			return BadAuthRequest("当前图片模型未声明此计价参数：" + name)
		}
		if value == "" || value == "*" {
			continue
		}
		if !p.Accepts(imageParameterValue(p, value)) {
			return BadAuthRequest("价格档参数不在支持范围内：" + p.Label)
		}
		selector[name] = fmt.Sprint(p.CanonicalValue(imageParameterValue(p, value)))
	}
	return nil
}
