package generation

import (
	"fmt"
	"strconv"
	"strings"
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

// AdmitImageRequest 创建任务准入时解析图片尺寸与参数；执行阶段不再重复换算。
func AdmitImageRequest(input *Input) error {
	return finishImageRequest(input)
}

func finishImageRequest(input *Input) error {
	if input == nil || input.Config.CapabilityConfig == nil {
		return fmt.Errorf("当前图片模型能力参数无效")
	}
	image := input.Config.CapabilityConfig.Image
	if image == nil {
		return fmt.Errorf("当前图片模型能力参数无效")
	}
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	if err := imageSizePresetReady(image, protocolID); err != nil {
		return err
	}
	if image.Parameters != nil {
		if err := applyDeclaredImageParameters(input); err != nil {
			return err
		}
		if err := validateGPTImage2CustomSize(image, input.Config.Model, input.Config.Size); err != nil {
			return err
		}
		return validateImageTask(input)
	}
	if image.Size.Parameter != "size" && imageSizePixelOutbound(image, protocolID) {
		if err := validateImageTask(input); err != nil {
			return err
		}
		return applyImageSizeResolution(input)
	}
	if err := validateGPTImage2CustomSize(image, input.Config.Model, input.Config.Size); err != nil {
		return err
	}
	if err := applyImageSizeResolution(input); err != nil {
		return err
	}
	return validateImageTask(input)
}

func validateGPTImage2CustomSize(image *ImageCapabilityConfig, model, size string) error {
	if image == nil || image.Parameters != nil || image.Size.Parameter != "size" || !image.Size.AllowCustom {
		return nil
	}
	modelName := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(model), "models/")))
	if !strings.HasPrefix(modelName, "gpt-image-2") {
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

func applyDeclaredImageParameters(input *Input) error {
	image := input.Config.CapabilityConfig.Image
	values := map[string]any{}
	for key, value := range input.ImageParameters {
		values[key] = value
	}
	if size := strings.TrimSpace(input.Config.Size); size != "" {
		values["size"] = size
		if key := strings.TrimSpace(image.Size.Parameter); key != "" && key != "none" && key != "size" {
			values[key] = size
		}
	}
	if resolution := strings.TrimSpace(input.Config.ImageResolution); resolution != "" {
		values["imageResolution"] = resolution
	}
	if quality := strings.TrimSpace(input.Config.Quality); quality != "" {
		values["quality"] = quality
	}
	if count := strings.TrimSpace(input.Config.Count); count != "" {
		values["count"] = count
	}
	tier := imageSelectionTier(image, input)
	for _, field := range image.Parameters {
		if field.Name != "size" || !imageParameterEnabled(field) || field.Encoding != "pixels" {
			continue
		}
		pixels, err := resolveImageTaskSize(image, input.Config.InterfaceType, fmt.Sprint(values["size"]), tier)
		if err != nil {
			return err
		}
		if strings.Contains(pixels, ":") {
			return fmt.Errorf("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		values["size"] = pixels
		input.Config.Size = pixels
	}
	declared := map[string]struct{}{}
	for _, field := range image.Parameters {
		if imageParameterEnabled(field) {
			declared[field.Name] = struct{}{}
		}
	}
	filtered := map[string]any{}
	for key, value := range values {
		if _, ok := declared[key]; ok {
			filtered[key] = value
		}
	}
	input.ImageParameters = filtered
	if size, ok := stringParameter(filtered, "size"); ok {
		input.Config.Size = size
	}
	if resolution, ok := stringParameter(filtered, "imageResolution"); ok {
		input.Config.ImageResolution = resolution
	}
	if quality, ok := stringParameter(filtered, "quality"); ok {
		input.Config.Quality = quality
	}
	if count, ok := stringParameter(filtered, "count"); ok {
		input.Config.Count = count
	}
	for _, field := range image.Parameters {
		if field.Name != "size" || !imageParameterEnabled(field) || field.Encoding != "ratio" || !strings.Contains(input.Config.Size, "x") {
			continue
		}
		ratio := imageSizeRatioForDeclaredPreset(image, input.Config.Size, tier)
		if ratio == "" {
			return fmt.Errorf("当前像素尺寸缺少明确的比例映射")
		}
		input.Config.Size = ratio
		input.ImageParameters["size"] = ratio
	}
	return nil
}

func applyImageSizeResolution(input *Input) error {
	image := input.Config.CapabilityConfig.Image
	resolved, err := resolveImageTaskSize(image, input.Config.InterfaceType, input.Config.Size, imageSelectionTier(image, input))
	if err != nil {
		return err
	}
	if resolved == input.Config.Size {
		return nil
	}
	input.Config.Size = resolved
	key := strings.TrimSpace(image.Size.Parameter)
	if key == "" || key == "none" {
		key = "size"
	}
	if input.ImageParameters == nil {
		input.ImageParameters = map[string]any{}
	}
	input.ImageParameters[key] = resolved
	return nil
}

func imageSizePresetReady(image *ImageCapabilityConfig, protocolID string) error {
	if image == nil || !imageSizePixelOutbound(image, protocolID) || !imageSizeClientSubmitsRatio(image) {
		return nil
	}
	if len(activeImageSizePresets(image)) == 0 {
		return fmt.Errorf("当前图片模型缺少像素尺寸换算表，无法把比例换算成上游像素尺寸")
	}
	return nil
}

func imageSizePixelOutbound(image *ImageCapabilityConfig, protocolID string) bool {
	if image == nil {
		return false
	}
	if image.Parameters != nil {
		for _, field := range image.Parameters {
			if field.Name == "size" && imageParameterEnabled(field) {
				return field.Encoding == "pixels"
			}
		}
		return false
	}
	if image.Size.Parameter == "size" {
		return true
	}
	return image.Size.Parameter == "aspect_ratio" && strings.TrimSpace(protocolID) == "openai-image"
}

func imageSizeClientSubmitsRatio(image *ImageCapabilityConfig) bool {
	if image.Size.Parameter == "aspect_ratio" || image.Size.AllowCustom {
		return true
	}
	if strings.Contains(image.Size.Default, ":") {
		return true
	}
	for _, value := range image.Size.Values {
		if strings.Contains(value, ":") {
			return true
		}
	}
	return false
}

func resolveImageTaskSize(image *ImageCapabilityConfig, protocolID, size, tier string) (string, error) {
	if image == nil {
		return size, nil
	}
	value := strings.TrimSpace(size)
	if value == "" || strings.EqualFold(value, "auto") {
		return size, nil
	}
	pixelOutbound := imageSizePixelOutbound(image, protocolID)
	if !pixelOutbound && image.Size.Parameter != "aspect_ratio" {
		return size, nil
	}
	if tier == "" {
		if only := singlePresetTier(activeImageSizePresets(image)); only != "" {
			tier = only
		}
	}
	preset, ok := declaredImageSizePreset(activeImageSizePresets(image), value, tier)
	if !ok {
		if pixelOutbound && strings.Contains(value, ":") {
			return "", fmt.Errorf("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		return size, nil
	}
	if pixelOutbound {
		pixels := strings.TrimSpace(preset.Size)
		if pixels == "" || strings.Contains(pixels, ":") {
			return "", fmt.Errorf("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		return pixels, nil
	}
	if image.Size.Parameter == "aspect_ratio" {
		if ratio := strings.TrimSpace(preset.Ratio); ratio != "" {
			return ratio, nil
		}
	}
	return size, nil
}

func imageSizeRatioForDeclaredPreset(image *ImageCapabilityConfig, size, tier string) string {
	if image == nil {
		return ""
	}
	value := strings.TrimSpace(size)
	if value == "" || !strings.ContainsAny(value, "xX×") {
		return ""
	}
	preset, ok := declaredImageSizePreset(activeImageSizePresets(image), value, imagePresetSelectionTier(image, tier))
	if !ok {
		return ""
	}
	return strings.TrimSpace(preset.Ratio)
}

func declaredImageSizePreset(presets []ImageSizePreset, value, tier string) (ImageSizePreset, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "auto") || tier == "" {
		return ImageSizePreset{}, false
	}
	ratio := ""
	if strings.Contains(value, ":") {
		ratio = normalizeDeclaredImageRatio(value)
	}
	for _, preset := range presets {
		if !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			continue
		}
		if ratio != "" && normalizeDeclaredImageRatio(preset.Ratio) == ratio {
			return preset, true
		}
		if strings.EqualFold(strings.TrimSpace(preset.Size), value) {
			return preset, true
		}
	}
	return ImageSizePreset{}, false
}

func validateImagePresetSelection(image *ImageCapabilityConfig, tier, ratio string) error {
	if image == nil || image.Size.Parameter != "aspect_ratio" || image.Size.AllowCustom || len(image.Size.Presets) == 0 || ratio == "" || strings.EqualFold(ratio, "auto") {
		return nil
	}
	selected := imagePresetSelectionTier(image, tier)
	if selected == "" {
		if only := singlePresetTier(activeImageSizePresets(image)); only != "" {
			selected = only
		}
	}
	if selected == "" {
		return fmt.Errorf("当前分辨率不支持所选图片宽高比")
	}
	for _, preset := range activeImageSizePresets(image) {
		if strings.EqualFold(preset.Tier, selected) && normalizeDeclaredImageRatio(preset.Ratio) == normalizeDeclaredImageRatio(ratio) {
			return nil
		}
	}
	return fmt.Errorf("当前分辨率不支持所选图片宽高比")
}

func imageSelectionTier(image *ImageCapabilityConfig, input *Input) string {
	if image == nil || input == nil {
		return ""
	}
	value := strings.TrimSpace(input.Config.Quality)
	if image.Resolution.Supported {
		value = strings.TrimSpace(input.Config.ImageResolution)
	}
	return imagePresetSelectionTier(image, imageSelectionValue(image, value))
}

func imageSelectionValue(image *ImageCapabilityConfig, value string) string {
	if strings.EqualFold(value, "auto") || strings.EqualFold(value, "any") || strings.TrimSpace(value) == "" {
		if image != nil && image.Resolution.Supported {
			return strings.TrimSpace(image.Resolution.Default)
		}
		if image != nil {
			return strings.TrimSpace(image.Quality.Default)
		}
	}
	return strings.TrimSpace(value)
}

func imagePresetSelectionTier(image *ImageCapabilityConfig, value string) string {
	value = strings.TrimSpace(value)
	if image == nil || value == "" || strings.EqualFold(value, "auto") || strings.EqualFold(value, "any") {
		return ""
	}
	if image.Resolution.Supported {
		for _, item := range image.Resolution.Values {
			if strings.EqualFold(strings.TrimSpace(item), value) {
				return strings.TrimSpace(item)
			}
		}
	}
	if image.ResolutionUsesQuality {
		for _, item := range image.Quality.Values {
			if strings.EqualFold(strings.TrimSpace(item), value) {
				return strings.TrimSpace(item)
			}
		}
	}
	for _, preset := range image.Size.Presets {
		if strings.EqualFold(strings.TrimSpace(preset.Tier), value) {
			return strings.TrimSpace(preset.Tier)
		}
	}
	return ""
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
	for _, field := range image.Parameters {
		if field.Name == "imageResolution" && field.Default != nil && fmt.Sprint(field.Default) != "" && fmt.Sprint(field.Default) != "auto" {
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

func normalizeDeclaredImageRatio(value string) string {
	ratio := strings.TrimSpace(strings.ToLower(strings.ReplaceAll(value, "×", "x")))
	if strings.Contains(ratio, ":") {
		left, right, found := strings.Cut(ratio, ":")
		if !found {
			return ratio
		}
		width, widthErr := strconv.Atoi(left)
		height, heightErr := strconv.Atoi(right)
		if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
			return ratio
		}
		divisor := imageDimensionGCD(width, height)
		return strconv.Itoa(width/divisor) + ":" + strconv.Itoa(height/divisor)
	}
	parts := strings.Split(ratio, "x")
	if len(parts) != 2 {
		return ""
	}
	width, widthErr := strconv.Atoi(parts[0])
	height, heightErr := strconv.Atoi(parts[1])
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return ""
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
func ResolveImageTaskSizeForContract(image *ImageCapabilityConfig, protocolID, size, tier string) (string, error) {
	return resolveImageTaskSize(image, protocolID, size, tier)
}

// ImageSizeRatioForContract 把像素尺寸反查为声明比例。
func ImageSizeRatioForContract(image *ImageCapabilityConfig, size, tier string) string {
	return imageSizeRatioForDeclaredPreset(image, size, tier)
}

// ImageSizePixelOutboundForContract 判断图片是否按像素出站。
func ImageSizePixelOutboundForContract(image *ImageCapabilityConfig, protocolID string) bool {
	return imageSizePixelOutbound(image, protocolID)
}
