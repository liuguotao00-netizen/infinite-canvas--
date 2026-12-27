package service

import (
	"fmt"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"strconv"
	"strings"
)

// BindDeclaredImageFields 把请求里协议声明的尺寸、分辨率写到任务字段上。
// 只认能力合同里的参数名，不把其他字段当成尺寸。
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
	return profile.Size.Parameter == "aspect_ratio" && strings.TrimSpace(protocol) == string(channelsdto.ChannelInterfaceOpenAIImage)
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
		tier := declaredImageResolutionTier(value)
		if tier == "" || seen[tier] {
			return
		}
		seen[tier] = true
		tiers = append(tiers, tier)
	}
	if profile.Resolution.Supported {
		for _, value := range profile.Resolution.Values {
			add(value)
		}
		add(profile.Resolution.Default)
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
