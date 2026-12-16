package generation

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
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
		return validateImageTask(profile, *taskInput)
	}
	if imageSizeResolutionAfterValidation(profile, taskInput.Config.InterfaceType) {
		if err := validateImageTask(profile, *taskInput); err != nil {
			return err
		}
		applyImageSizeResolution(input, taskInput, profile)
		return nil
	}
	applyImageSizeResolution(input, taskInput, profile)
	return validateImageTask(profile, *taskInput)
}

func validateImageTask(profile *ImageCapabilityConfig, input Input) error {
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
	if input.Config.InterfaceType == string(model.ChannelInterfaceGrokImage) && modelName == "grok-imagine-image-quality" {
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
		if profile.References.MaxImageBytes > 0 && media.Bytes > profile.References.MaxImageBytes {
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
	if err := validateImagePresetSelection(profile, qualityForImageValidation(selectionTier, firstNonEmpty(profile.Resolution.Default, profile.Quality.Default)), firstNonEmpty(resolvedRatio, input.Config.Size, profile.Size.Default)); err != nil {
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
	return firstNonEmpty(quality, fallback)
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

func imageResolutionTier(quality string) string {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "1k", "low":
		return "1k"
	case "1.5k":
		return "1.5k"
	case "2k", "medium":
		return "2k"
	case "4k", "high":
		return "4k"
	default:
		return ""
	}
}

func declaredImageResolutionTier(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1k", "1.5k", "2k", "4k":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

// Legacy aliases are meaningful only when the model explicitly declares resolution tiers.
// Ordinary image quality never selects a pixel preset.
func imagePresetSelectionTier(profile *ImageCapabilityConfig, value string) string {
	if profile == nil {
		return ""
	}
	if profile.Parameters != nil {
		if profile.Resolution.Supported && containsCapabilityString(profile.Resolution.Values, value) {
			return value
		}
		if !profile.Resolution.Supported {
			if tier, ok := singleImageSizeTier(profile); ok {
				return tier
			}
		}
		return ""
	}
	if tier := declaredImageResolutionTier(value); tier != "" {
		return tier
	}
	if profile.Resolution.Supported || (profile.Quality.Supported && profile.ResolutionUsesQuality) {
		return imageResolutionTier(value)
	}
	for _, quality := range profile.Quality.Values {
		if declaredImageResolutionTier(quality) != "" {
			return imageResolutionTier(value)
		}
	}
	return ""
}

func imagePresetDefaultTier(profile *ImageCapabilityConfig) string {
	if profile == nil {
		return ""
	}
	if profile.Resolution.Supported {
		return imagePresetSelectionTier(profile, profile.Resolution.Default)
	}
	return imagePresetSelectionTier(profile, profile.Quality.Default)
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
func imageSizePixelOutbound(profile *ImageCapabilityConfig, protocol string) bool {
	if profile == nil {
		return false
	}
	if profile.Parameters != nil {
		for _, field := range profile.Parameters {
			if field.Name == "size" && imageParameterEnabled(field) {
				return field.Encoding == "pixels"
			}
		}
		return false
	}
	if profile.Size.Parameter == "size" {
		return true
	}
	return profile.Size.Parameter == "aspect_ratio" && strings.TrimSpace(protocol) == string(model.ChannelInterfaceOpenAIImage)
}

// imageSizeClientSubmitsRatio 表示画布会按比例提交尺寸。
func imageSizeClientSubmitsRatio(profile *ImageCapabilityConfig) bool {
	if profile == nil {
		return false
	}
	if profile.Size.Parameter == "aspect_ratio" || profile.Size.AllowCustom {
		return true
	}
	if strings.Contains(profile.Size.Default, ":") {
		return true
	}
	for _, value := range profile.Size.Values {
		if strings.Contains(value, ":") {
			return true
		}
	}
	return false
}

func imageSizePresetMissingExact(profile *ImageCapabilityConfig, protocol string) bool {
	if profile == nil {
		return false
	}
	return imageSizePixelOutbound(profile, protocol) && len(profile.Size.Presets) == 0 && imageSizeClientSubmitsRatio(profile)
}

func imageSizePresetMissing(profile *ImageCapabilityConfig, protocol string) bool {
	if !imageSizePresetMissingExact(profile, protocol) {
		return false
	}
	if profile.Parameters != nil {
		return true
	}
	return len(imageSizeDeclaredTiers(profile)) > 0
}

func imageSizeDeclaredTiers(profile *ImageCapabilityConfig) []string {
	tiers := make([]string, 0, 3)
	seen := make(map[string]bool, 3)
	add := func(value string) {
		tier := imageResolutionTier(value)
		if tier == "" || seen[tier] {
			return
		}
		seen[tier] = true
		tiers = append(tiers, tier)
	}
	if profile.Quality.Supported {
		for _, value := range profile.Quality.Values {
			add(value)
		}
	}
	add(profile.Quality.Default)
	return tiers
}

// ImageSizePresetReadyError 在出网需要像素、客户端按比例提交、又没有换算表时失败关闭。
func ImageSizePresetReadyError(profile *ImageCapabilityConfig, protocol string) error {
	return imageSizePresetReadyError(profile, protocol)
}

func imageSizePresetReadyError(profile *ImageCapabilityConfig, protocol string) error {
	if !imageSizePresetMissing(profile, protocol) {
		return nil
	}
	return fmt.Errorf("当前图片模型缺少像素尺寸换算表，无法把比例换算成上游像素尺寸")
}

func imageSizeResolutionEnabled(profile *ImageCapabilityConfig, interfaceType string) bool {
	return profile != nil && imageSizePixelOutbound(profile, interfaceType) && len(profile.Size.Presets) > 0
}

func imageSizeResolutionAfterValidation(profile *ImageCapabilityConfig, interfaceType string) bool {
	return profile != nil && profile.Size.Parameter != "size" && imageSizeResolutionEnabled(profile, interfaceType)
}

// applyImageSizeResolution 把换算结果写回任务输入，保证持久化的任务输入已是可执行值。
func applyImageSizeResolution(input map[string]any, taskInput *Input, profile *ImageCapabilityConfig) {
	if taskInput == nil || profile == nil {
		return
	}
	tier := taskInput.Config.Quality
	if profile.Resolution.Supported {
		tier = taskInput.Config.ImageResolution
	}
	resolved := resolveImageTaskSize(profile, taskInput.Config.InterfaceType, taskInput.Config.Size, tier)
	if resolved == taskInput.Config.Size {
		return
	}
	taskInput.Config.Size = resolved
	if config, ok := input["config"].(map[string]any); ok {
		config["size"] = resolved
	}
}

func validateGPTImage2CustomSize(image *ImageCapabilityConfig, modelName, size string) error {
	if image == nil || image.Parameters != nil || image.Size.Parameter != "size" || !image.Size.AllowCustom {
		return nil
	}
	name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(modelName), "models/")))
	if !strings.HasPrefix(name, "gpt-image-2") {
		return nil
	}
	size = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(size, "×", "x")))
	if size == "" || size == "auto" || containsCapabilityString(image.Size.Values, size) {
		return nil
	}
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return fmt.Errorf("自定义图片尺寸请使用宽x高，例如 3840x1920")
	}
	width, widthErr := strconv.Atoi(parts[0])
	height, heightErr := strconv.Atoi(parts[1])
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return fmt.Errorf("图片尺寸必须是正整数")
	}
	if width%16 != 0 || height%16 != 0 {
		return fmt.Errorf("图片尺寸宽高必须是 16 的倍数")
	}
	if max(width, height) > 3840 {
		return fmt.Errorf("图片尺寸最长边不能超过 3840px")
	}
	if max(width, height) > min(width, height)*3 {
		return fmt.Errorf("图片宽高比不能超过 3:1")
	}
	pixels := int64(width) * int64(height)
	if pixels < 655360 || pixels > 8294400 {
		return fmt.Errorf("图片总像素需在 655360 到 8294400 之间")
	}
	return nil
}

func applyImageParameterValues(taskInput *Input, profile *ImageCapabilityConfig) error {
	if taskInput == nil || profile == nil || profile.Parameters == nil {
		return nil
	}
	parameters := imageProtocolParameters(profile.Parameters)
	values := declaredImageParameterValues(map[string]any{
		"size": taskInput.Config.Size, "imageResolution": taskInput.Config.ImageResolution, "quality": taskInput.Config.Quality,
		"count": taskInput.Config.Count, "transparentBackground": taskInput.Config.TransparentBackground,
		"imageParameters": taskInput.ImageParameters,
	}, parameters)
	for _, field := range parameters {
		if field.Name != "size" || field.Accepts(values["size"]) {
			continue
		}
		size := fmt.Sprint(values["size"])
		if pixels := resolveImageTaskSize(profile, taskInput.Config.InterfaceType, size, taskInput.Config.ImageResolution); field.Encoding == "pixels" && field.Accepts(pixels) {
			values["size"] = pixels
		} else if ratio := imageSizeRatioForDeclaredPreset(profile, size, taskInput.Config.ImageResolution); ratio != "" && field.Accepts(ratio) {
			values["size"] = ratio
		}
	}
	resolved, err := resolveDeclaredImageParameterValues(parameters, values)
	if err != nil {
		return err
	}
	taskInput.ImageParameters = resolved
	text := func(name string) string {
		if value, exists := resolved[name]; exists {
			return fmt.Sprint(value)
		}
		return ""
	}
	taskInput.Config.Size = text("size")
	taskInput.Config.ImageResolution = text("imageResolution")
	taskInput.Config.Quality = text("quality")
	taskInput.Config.Count = text("count")
	taskInput.Config.TransparentBackground = text("transparentBackground")
	if imageSizePixelOutbound(profile, taskInput.Config.InterfaceType) {
		taskInput.Config.Size = resolveImageTaskSize(profile, taskInput.Config.InterfaceType, taskInput.Config.Size, taskInput.Config.ImageResolution)
		if strings.Contains(taskInput.Config.Size, ":") {
			return fmt.Errorf("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		for _, field := range parameters {
			if field.Name == "size" && field.Accepts(taskInput.Config.Size) {
				taskInput.ImageParameters["size"] = taskInput.Config.Size
			}
		}
	} else {
		for _, field := range parameters {
			if field.Name == "size" && field.IsEnabled() && field.Encoding == "ratio" && strings.Contains(taskInput.Config.Size, "x") {
				ratio := imageSizeRatioForDeclaredPreset(profile, taskInput.Config.Size, taskInput.Config.ImageResolution)
				if ratio == "" {
					return fmt.Errorf("当前像素尺寸缺少明确的比例映射")
				}
				taskInput.Config.Size = ratio
			}
		}
	}
	return nil
}

func imageProtocolParameters(items []ImageProtocolParameter) []protocol.ImageParameter {
	if items == nil {
		return nil
	}
	out := make([]protocol.ImageParameter, 0, len(items))
	for _, item := range items {
		parameterType := item.Type
		if parameterType == "" {
			parameterType = "string"
		}
		out = append(out, protocol.ImageParameter{
			Name: item.Name, Label: item.Label, Type: parameterType, Description: item.Description,
			Values: item.Values, Min: item.Min, Max: item.Max, Step: item.Step, MaxLength: item.MaxLength,
			Default: item.Default, Required: item.Required, Pricing: item.Pricing, Binding: item.Binding,
			Encoding: item.Encoding, Models: item.Models, Enabled: item.Enabled,
		})
	}
	return out
}

func declaredImageParameterValues(config map[string]any, parameters []protocol.ImageParameter) map[string]any {
	values := map[string]any{}
	for _, parameter := range parameters {
		if !parameter.IsEnabled() {
			continue
		}
		if value, exists := config[parameter.Name]; exists && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
			values[parameter.Name] = value
		}
	}
	if extras, ok := config["imageParameters"].(map[string]any); ok {
		for name, value := range extras {
			values[name] = value
		}
	}
	if encoded, ok := config["imageParameters"].(string); ok && encoded != "" {
		var extras map[string]any
		if json.Unmarshal([]byte(encoded), &extras) == nil {
			for name, value := range extras {
				values[name] = value
			}
		}
	}
	return values
}

func resolveDeclaredImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	allowed := map[string]protocol.ImageParameter{}
	result := map[string]any{}
	for _, parameter := range parameters {
		if !parameter.IsEnabled() {
			continue
		}
		allowed[parameter.Name] = parameter
		if parameter.Default != nil {
			result[parameter.Name] = parameter.CanonicalValue(parameter.Default)
		}
	}
	for name, value := range values {
		parameter, ok := allowed[name]
		if !ok {
			return nil, fmt.Errorf("当前图片模型未启用参数：%s", name)
		}
		value = coerceImageParameterValue(parameter, value)
		if !parameter.Accepts(value) {
			return nil, fmt.Errorf("图片参数超出支持范围：%s", parameter.Label)
		}
		value = parameter.CanonicalValue(value)
		if value != nil && value != "" {
			result[name] = value
		}
	}
	for _, parameter := range parameters {
		if parameter.IsEnabled() && parameter.Required && (result[parameter.Name] == nil || result[parameter.Name] == "") {
			return nil, fmt.Errorf("请填写图片参数：%s", parameter.Label)
		}
	}
	return result, nil
}

func coerceImageParameterValue(parameter protocol.ImageParameter, value any) any {
	text, ok := value.(string)
	if !ok || parameter.Type == "string" {
		return value
	}
	switch parameter.Type {
	case "boolean":
		if parsed, err := strconv.ParseBool(text); err == nil {
			return parsed
		}
	case "number", "integer":
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return parsed
		}
	}
	return value
}

func activeImageSizePresets(image *ImageCapabilityConfig) []ImageSizePreset {
	if image == nil {
		return nil
	}
	if image.Parameters == nil || image.Resolution.Supported {
		return image.Size.Presets
	}
	declaresResolution := false
	for _, field := range image.Parameters {
		declaresResolution = declaresResolution || field.Name == "imageResolution"
	}
	if !declaresResolution && image.Size.Parameter == "size" {
		return image.Size.Presets
	}
	tier, ok := singleImageSizeTier(image)
	if !ok {
		return nil
	}
	result := make([]ImageSizePreset, 0, len(image.Size.Presets))
	for _, preset := range image.Size.Presets {
		if preset.Tier == tier {
			result = append(result, preset)
		}
	}
	return result
}

func singleImageSizeTier(image *ImageCapabilityConfig) (string, bool) {
	if image == nil {
		return "", false
	}
	if strings.TrimSpace(image.Size.DefaultTier) != "" {
		return strings.TrimSpace(image.Size.DefaultTier), true
	}
	for _, field := range image.Parameters {
		if field.Name == "imageResolution" && field.Default != nil && field.Default != "auto" {
			return fmt.Sprint(field.Default), true
		}
	}
	for _, preset := range image.Size.Presets {
		if preset.Size == image.Size.Default {
			return preset.Tier, true
		}
	}
	if len(image.Size.Presets) == 0 {
		return "", true
	}
	tier := image.Size.Presets[0].Tier
	for _, preset := range image.Size.Presets {
		if preset.Tier != tier {
			return "", false
		}
	}
	return tier, true
}

func singlePresetTier(presets []ImageSizePreset) string {
	if len(presets) == 0 {
		return ""
	}
	tier := strings.TrimSpace(presets[0].Tier)
	for _, preset := range presets[1:] {
		if !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			return ""
		}
	}
	return tier
}

func imageParameterEnabled(field ImageProtocolParameter) bool {
	return field.Enabled == nil || *field.Enabled
}

func stringParameter(values map[string]any, key string) (string, bool) {
	raw, ok := values[key]
	if !ok || raw == nil {
		return "", false
	}
	switch value := raw.(type) {
	case string:
		text := strings.TrimSpace(value)
		return text, text != ""
	default:
		text := strings.TrimSpace(fmt.Sprint(value))
		return text, text != "" && text != "<nil>"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// ResolveImageTaskSizeForContract 供准入阶段把比例/分辨率换算为出站像素。
func ResolveImageTaskSizeForContract(image *ImageCapabilityConfig, protocolID, size, quality string) string {
	return resolveImageTaskSize(image, protocolID, size, quality)
}

// ImageSizeRatioForContract 把像素尺寸反查为声明比例。
func ImageSizeRatioForContract(image *ImageCapabilityConfig, size, quality string) string {
	return imageSizeRatioForDeclaredPreset(image, size, quality)
}

// ImageSizePixelOutboundForContract 判断图片是否按像素出站。
func ImageSizePixelOutboundForContract(image *ImageCapabilityConfig, protocolID string) bool {
	return imageSizePixelOutbound(image, protocolID)
}
