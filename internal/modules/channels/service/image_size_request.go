package service

import (
	"fmt"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/kernel"
	"strconv"
	"strings"
	"unicode/utf8"
)

// BindDeclaredImageFields 把请求里协议声明的尺寸、分辨率写到任务字段上。
// 只认能力合同里的参数名，不把其他字段当成尺寸。
func BindDeclaredImageFields(input *Input, profile *ModelCapabilityConfig) {
	if input == nil || profile == nil || profile.Image == nil || strings.ToLower(strings.TrimSpace(input.Mode)) != "image" {
		return
	}
	image := profile.Image
	key := strings.TrimSpace(image.Size.Parameter)
	if key != "" && key != "none" && key != "size" {
		if value, ok := stringParameter(input.ImageParameters, key); ok {
			input.Config.Size = value
		}
	}
	if image.Resolution.Supported {
		if value, ok := stringParameter(input.ImageParameters, "imageResolution"); ok {
			input.Config.ImageResolution = value
		}
	}
}

// ValidateImageTaskWithResolvedSize 是图片任务准入入口：先按声明换算尺寸并写回任务，再校验。
// 比例型线路在校验通过后才写回像素，避免未声明的比例被提前改写。
func ValidateImageTaskWithResolvedSize(input map[string]any, taskInput *Input, profile *ImageCapabilityConfig) error {
	return ValidateImageTaskWithResolvedSizeWithOptions(input, taskInput, profile, CapabilityValidationOptions{})
}

// ValidateImageTaskWithResolvedSizeWithOptions 按图片能力合同与压缩开关执行图片准入校验。
func ValidateImageTaskWithResolvedSizeWithOptions(input map[string]any, taskInput *Input, profile *ImageCapabilityConfig, opts CapabilityValidationOptions) error {
	if taskInput == nil || profile == nil {
		return nil
	}
	if profile.Parameters != nil {
		if err := applyImageParameterValues(taskInput, profile); err != nil {
			return err
		}
		if config, ok := input["config"].(map[string]any); ok {
			config["imageParameters"] = taskInput.ImageParameters
			config["size"], config["quality"], config["imageResolution"] = taskInput.Config.Size, taskInput.Config.Quality, taskInput.Config.ImageResolution
			config["count"], config["transparentBackground"] = taskInput.Config.Count, taskInput.Config.TransparentBackground
		}
		return validateImageTaskWithCompress(profile, *taskInput, opts.ImageCompressEnabled)
	}
	if imageSizeResolutionAfterValidation(profile, taskInput.Config.InterfaceType) {
		if err := validateImageTaskWithCompress(profile, *taskInput, opts.ImageCompressEnabled); err != nil {
			return err
		}
		applyImageSizeResolution(input, taskInput, profile)
		return nil
	}
	applyImageSizeResolution(input, taskInput, profile)
	return validateImageTaskWithCompress(profile, *taskInput, opts.ImageCompressEnabled)
}

func validateImageTaskWithCompress(profile *ImageCapabilityConfig, input Input, compressEnabled bool) error {
	if profile == nil {
		return nil
	}
	if profile.Parameters != nil {
		if err := validateImageParameterValues(profile, input.ImageParameters); err != nil {
			return err
		}
	}
	if limit := profile.References.PromptMaxChars; limit > 0 && utf8.RuneCountInString(input.Prompt) > limit {
		return fmt.Errorf("提示词超过当前图片模型 %d 字符上限", limit)
	}
	modelName := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(input.Config.Model)), "models/")
	if input.Config.InterfaceType == string(channelsdto.ChannelInterfaceGrokImage) && modelName == "grok-imagine-image-quality" {
		const maxPromptBytes = 8000
		prompt := input.Prompt
		if system := strings.TrimSpace(input.Config.SystemPrompt); system != "" {
			prompt = system + "\n\n" + prompt
		}
		if len(prompt) > maxPromptBytes {
			return fmt.Errorf("Grok 图片完整提示词为 %d UTF-8 字节，超过上游 %d 字节限制。系统不会自动删改；请精简当前输入、连线文本、角色卡、画风或模板内容后重试", len(prompt), maxPromptBytes)
		}
	}
	if len(input.ReferenceImages) > profile.References.MaxImages {
		return fmt.Errorf("当前图片模型最多支持 %d 张参考图", profile.References.MaxImages)
	}
	for _, media := range input.ReferenceImages {
		if !imageReferenceWithinSizeLimit(media, profile.References.MaxImageBytes, compressEnabled) {
			return fmt.Errorf("参考图片文件超过当前模型大小限制")
		}
	}
	if input.Mask != nil && !profile.References.MaskSupported {
		return fmt.Errorf("当前图片模型不支持蒙版编辑")
	}
	quality := strings.TrimSpace(input.Config.Quality)
	resolution := strings.TrimSpace(input.Config.ImageResolution)
	if profile.Resolution.Supported && resolution != "" && !strings.EqualFold(resolution, "auto") && !strings.EqualFold(resolution, "any") && !containsCapabilityString(profile.Resolution.Values, resolution) {
		return fmt.Errorf("图片分辨率不在当前模型支持范围内")
	}
	selectionTier := quality
	if profile.Resolution.Supported {
		selectionTier = resolution
	}
	// 比例型线路会在任务输入边界把画布比例换算成 preset 像素值。换算结果必须继续通过同一套尺寸校验。
	resolvedRatio := imageSizeRatioForDeclaredPreset(profile, input.Config.Size, qualityForImageValidation(selectionTier, profile.Resolution.Default))
	if profile.Size.Parameter != "none" && !profile.Size.AllowCustom && strings.TrimSpace(input.Config.Size) != "" &&
		!containsCapabilityString(profile.Size.Values, input.Config.Size) && resolvedRatio == "" {
		return fmt.Errorf("图片尺寸不在当前模型支持范围内")
	}
	if err := validateGPTImage2CustomSize(profile, input.Config.Model, input.Config.Size); err != nil {
		return err
	}
	if profile.Quality.Supported && len(profile.Quality.Values) > 0 && quality != "" && !strings.EqualFold(quality, "auto") && !strings.EqualFold(quality, "any") && !containsCapabilityString(profile.Quality.Values, quality) {
		return fmt.Errorf("图片质量不在当前模型支持范围内")
	}
	if err := validateImagePresetSelection(profile, qualityForImageValidation(selectionTier, kernel.FirstNonEmpty(profile.Resolution.Default, profile.Quality.Default)), kernel.FirstNonEmpty(resolvedRatio, input.Config.Size, profile.Size.Default)); err != nil {
		return err
	}
	count, err := strconv.Atoi(strings.TrimSpace(input.Config.Count))
	if err == nil && count > profile.MaxOutputs {
		return fmt.Errorf("当前图片模型单次最多生成 %d 张", profile.MaxOutputs)
	}
	return nil
}

func qualityForImageValidation(quality string, fallback string) string {
	if strings.EqualFold(quality, "auto") || strings.EqualFold(quality, "any") {
		return fallback
	}
	return kernel.FirstNonEmpty(quality, fallback)
}

func validateImagePresetSelection(profile *ImageCapabilityConfig, quality, ratio string) error {
	if profile == nil || profile.Size.Parameter != "aspect_ratio" || profile.Size.AllowCustom || len(profile.Size.Presets) == 0 || ratio == "auto" {
		return nil
	}
	tier := imagePresetSelectionTier(profile, quality)
	if tier == "" {
		return nil
	}
	for _, preset := range profile.Size.Presets {
		if preset.Tier != tier {
			continue
		}
		if preset.Ratio == ratio {
			return nil
		}
	}
	return fmt.Errorf("当前分辨率不支持所选图片宽高比")
}

func imageSizeValueForDeclaredPreset(profile *ImageCapabilityConfig, size string, quality string) string {
	if profile == nil {
		return ""
	}
	preset, ok := declaredImageSizePreset(profile.Size.Presets, size, quality, imagePresetDefaultTier(profile))
	if !ok {
		return ""
	}
	if profile.Size.Parameter == "size" {
		return strings.TrimSpace(preset.Size)
	}
	return strings.TrimSpace(preset.Ratio)
}

// imageSizeRatioForDeclaredPreset 把已声明的 preset 像素值还原成它对应的比例。
// 只认当前档位的 preset，不用别的档位像素顶替。
func imageSizeRatioForDeclaredPreset(profile *ImageCapabilityConfig, size string, quality string) string {
	if profile == nil {
		return ""
	}
	value := strings.TrimSpace(size)
	if value == "" || !strings.ContainsAny(value, "xX") {
		return ""
	}
	if preset, ok := declaredImageSizePreset(profile.Size.Presets, value, imagePresetSelectionTier(profile, quality), imagePresetDefaultTier(profile)); ok {
		return strings.TrimSpace(preset.Ratio)
	}
	return ""
}

// DeclaredImageSizePreset 只按显式档位和比例/像素文本匹配预设。空档位可以命中，不跨档改写。
func DeclaredImageSizePreset(presets []ImageSizePreset, value string, quality string, fallbackQuality string) (ImageSizePreset, bool) {
	return declaredImageSizePreset(presets, value, quality, fallbackQuality)
}

func declaredImageSizePreset(presets []ImageSizePreset, value string, quality string, fallbackQuality string) (ImageSizePreset, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "auto") {
		return ImageSizePreset{}, false
	}
	tier := strings.TrimSpace(quality)
	if tier == "" {
		tier = strings.TrimSpace(fallbackQuality)
	}
	ratio := ""
	if strings.Contains(value, ":") {
		ratio = normalizeDeclaredImageRatio(value)
	}
	for _, preset := range presets {
		if tier != "" && !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			continue
		}
		if (ratio != "" && normalizeDeclaredImageRatio(preset.Ratio) == ratio) || strings.EqualFold(strings.TrimSpace(preset.Size), value) {
			return preset, true
		}
	}
	return ImageSizePreset{}, false
}

func normalizeDeclaredImageRatio(value string) string {
	ratio := strings.TrimSpace(strings.ToLower(strings.ReplaceAll(value, "×", "x")))
	left, right, found := strings.Cut(ratio, ":")
	if !found {
		return ratio
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(left))
	height, heightErr := strconv.Atoi(strings.TrimSpace(right))
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return ratio
	}
	divisor := imageDimensionGCD(width, height)
	return strconv.Itoa(width/divisor) + ":" + strconv.Itoa(height/divisor)
}

func imageDimensionGCD(left, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left < 1 {
		return 1
	}
	return left
}

func declaredImageResolutionTier(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1k", "1.5k", "2k", "4k":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

// imagePresetSelectionTier 仅匹配模型显式声明的分辨率档位（1k/1.5k/2k/4k），不映射旧 quality 别名。
func imagePresetSelectionTier(profile *ImageCapabilityConfig, value string) string {
	if profile == nil {
		return ""
	}
	trimmed := strings.TrimSpace(value)
	if strings.EqualFold(trimmed, "auto") || strings.EqualFold(trimmed, "any") {
		trimmed = ""
	}
	if profile.Parameters != nil {
		if trimmed != "" && profile.Resolution.Supported && containsCapabilityString(profile.Resolution.Values, trimmed) {
			return trimmed
		}
		if !profile.Resolution.Supported {
			if tier, ok := singleImageSizeTier(profile); ok {
				return tier
			}
		}
		return ""
	}
	return declaredImageResolutionTier(trimmed)
}

func imagePresetDefaultTier(profile *ImageCapabilityConfig) string {
	if profile == nil {
		return ""
	}
	var tier string
	if profile.Resolution.Supported {
		tier = imagePresetSelectionTier(profile, profile.Resolution.Default)
	} else {
		tier = imagePresetSelectionTier(profile, profile.Quality.Default)
	}
	if tier == "" && profile.Size.Parameter == "size" {
		if fallback, ok := singleImageSizeTier(profile); ok {
			return fallback
		}
	}
	return tier
}

// resolveImageTaskSize 把画布按比例保存的 size（如 16:9）换算成图片模型声明的 preset 像素尺寸。
// 未命中 preset 的组合不猜测，原样返回，交给能力校验拒绝。
func resolveImageTaskSize(profile *ImageCapabilityConfig, interfaceType string, size string, quality string) string {
	if profile == nil {
		return size
	}
	value := strings.TrimSpace(size)
	if value == "" || strings.EqualFold(value, "auto") {
		return size
	}
	preset, ok := declaredImageSizePreset(activeImageSizePresets(profile), value, imagePresetSelectionTier(profile, quality), imagePresetDefaultTier(profile))
	if !ok {
		return size
	}
	if imageSizePixelOutbound(profile, interfaceType) {
		return preset.Size
	}
	if profile.Size.Parameter == "aspect_ratio" {
		return strings.TrimSpace(preset.Ratio)
	}
	return size
}

// imageSizePixelOutbound 表示该线路出网需要像素尺寸。
// parameter=size 由字段本身要求像素；aspect_ratio 只在 OpenAI Images 上被翻成像素。
