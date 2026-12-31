package service

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

func containsCapabilityString(values []string, want string) bool {
	for _, item := range values {
		if item == want {
			return true
		}
	}
	return false
}

// VideoDurationSupported 报告视频合同是否校验时长。未声明时视为支持。
func VideoDurationSupported(value *VideoCapabilityConfig) bool {
	return value == nil || value.DurationSupported == nil || *value.DurationSupported
}

// ValidateTextCapabilityConfig 校验文本能力合同的窗口、输出上限和引用限制。
func ValidateTextCapabilityConfig(value *TextCapabilityConfig) error {
	if value == nil {
		return fmt.Errorf("请配置文本模型能力参数")
	}
	if value.ContextWindowTokens < 4096 || value.ContextWindowTokens > 10000000 {
		return fmt.Errorf("文本模型上下文窗口必须在 4096-10000000 Token 之间")
	}
	if value.MaxOutputTokens < 256 || value.MaxOutputTokens > 1000000 || value.MaxOutputTokens >= value.ContextWindowTokens {
		return fmt.Errorf("文本模型最大输出 Token 必须小于上下文窗口且在 256-1000000 之间")
	}
	if value.References.PromptMaxChars < 1 || value.References.PromptMaxChars > 1000000 {
		return fmt.Errorf("提示词最大字符数必须在 1-1000000 之间")
	}
	for name, number := range map[string]int{"最大图片引用数": value.References.MaxImages, "最大视频引用数": value.References.MaxVideos} {
		if number < 0 || number > 100 {
			return fmt.Errorf("%s必须在 0-100 之间", name)
		}
	}
	if value.References.MaxImageBytes < 0 || value.References.MaxVideoBytes < 0 {
		return fmt.Errorf("引用素材大小限制不能小于 0")
	}
	return nil
}

// ValidateImageCapabilityConfig 校验图片能力合同，并收口空的响应格式与关闭项。
func ValidateImageCapabilityConfig(value *ImageCapabilityConfig) error {
	if value == nil {
		return fmt.Errorf("请配置图片模型能力参数")
	}
	if value.ResponseFormat.Supported {
		switch strings.ToLower(strings.TrimSpace(value.ResponseFormat.Default)) {
		case "", "auto":
			value.ResponseFormat.Default = "auto"
		case "b64_json", "url":
			value.ResponseFormat.Default = strings.ToLower(strings.TrimSpace(value.ResponseFormat.Default))
		default:
			return fmt.Errorf("图片响应格式默认值仅支持 auto、b64_json 或 url")
		}
	} else {
		value.ResponseFormat.Default = "auto"
	}
	if value.References.PromptMaxChars < 1 || value.References.PromptMaxChars > 1000000 {
		return fmt.Errorf("提示词最大字符数必须在 1-1000000 之间")
	}
	if value.References.MaxImages < 0 || value.References.MaxImages > 100 || value.References.MaxImageBytes < 0 {
		return fmt.Errorf("图片引用限制无效")
	}
	if value.MaxOutputs < 1 || value.MaxOutputs > 100 {
		return fmt.Errorf("单次图片数量必须在 1-100 之间")
	}
	switch value.Size.Parameter {
	case "none":
		value.Size.Values = []string{}
		value.Size.Presets = nil
		value.Size.Default = "auto"
		value.Size.AllowCustom = false
	case "size", "aspect_ratio":
		if value.Parameters == nil && strings.TrimSpace(value.Size.Default) == "" {
			return fmt.Errorf("请配置默认图片尺寸或比例")
		}
		if !value.Size.AllowCustom && !containsCapabilityString(value.Size.Values, value.Size.Default) {
			return fmt.Errorf("默认图片尺寸必须属于支持值")
		}
	default:
		return fmt.Errorf("尺寸参数仅支持不发送、size 或 aspect_ratio")
	}
	seenPresets := map[string]bool{}
	for _, preset := range value.Size.Presets {
		if value.Parameters == nil && preset.Tier != "1k" && preset.Tier != "1.5k" && preset.Tier != "2k" && preset.Tier != "4k" {
			return fmt.Errorf("图片分辨率档位仅支持 1K、1.5K、2K、4K")
		}
		if value.Parameters != nil && value.Resolution.Supported && !containsCapabilityString(value.Resolution.Values, preset.Tier) {
			return fmt.Errorf("像素映射使用了未启用的分辨率")
		}
		parts := strings.Split(preset.Ratio, ":")
		if len(parts) != 2 {
			return fmt.Errorf("图片预设比例格式无效")
		}
		widthRatio, widthErr := strconv.Atoi(parts[0])
		heightRatio, heightErr := strconv.Atoi(parts[1])
		if widthErr != nil || heightErr != nil || widthRatio <= 0 || heightRatio <= 0 || widthRatio > 100000 || heightRatio > 100000 || value.Parameters == nil && max(widthRatio, heightRatio) > min(widthRatio, heightRatio)*3 {
			return fmt.Errorf("图片预设比例无效")
		}
		if preset.Width <= 0 || preset.Height <= 0 || max(preset.Width, preset.Height) > 100000 || preset.Size != fmt.Sprintf("%dx%d", preset.Width, preset.Height) {
			return fmt.Errorf("图片预设像素尺寸无效")
		}
		if value.Parameters == nil && (max(preset.Width, preset.Height) > 3840 || max(preset.Width, preset.Height) > min(preset.Width, preset.Height)*3 || preset.Width*preset.Height < 655360 || preset.Width*preset.Height > 8294400) {
			return fmt.Errorf("图片预设像素尺寸无效")
		}
		difference := preset.Width*heightRatio - preset.Height*widthRatio
		if difference < 0 {
			difference = -difference
		}
		if difference*1000 > preset.Height*widthRatio*25 {
			return fmt.Errorf("图片预设像素尺寸与宽高比不一致")
		}
		a, b := widthRatio, heightRatio
		for b != 0 {
			a, b = b, a%b
		}
		key := fmt.Sprintf("%s:%d:%d", preset.Tier, widthRatio/a, heightRatio/a)
		if seenPresets[key] {
			return fmt.Errorf("图片尺寸预设重复")
		}
		seenPresets[key] = true
		requestValue := preset.Size
		if value.Size.Parameter == "aspect_ratio" {
			requestValue = preset.Ratio
		}
		if !containsCapabilityString(value.Size.Values, requestValue) {
			if value.Size.AllowCustom {
				value.Size.Values = append(value.Size.Values, requestValue)
			} else {
				return fmt.Errorf("图片预设必须包含在尺寸支持值中")
			}
		}
	}
	if value.Quality.Supported {
		if value.Parameters == nil && (len(value.Quality.Values) == 0 || strings.TrimSpace(value.Quality.Default) == "" || !containsCapabilityString(value.Quality.Values, value.Quality.Default)) {
			return fmt.Errorf("请配置图片质量支持值和默认值")
		}
	} else {
		value.Quality.Values = []string{}
		value.Quality.Default = "auto"
	}
	if value.Resolution.Supported {
		if value.Parameters == nil && (len(value.Resolution.Values) == 0 || strings.TrimSpace(value.Resolution.Default) == "" || !containsCapabilityString(value.Resolution.Values, value.Resolution.Default)) {
			return fmt.Errorf("请配置图片分辨率支持值和默认值")
		}
	} else {
		value.Resolution.Values = []string{}
		value.Resolution.Default = "auto"
	}
	if !value.TransparentBackground.Supported {
		value.TransparentBackground.Default = false
	}
	defaultTier := strings.TrimSpace(value.Size.DefaultTier)
	if defaultTier == "" {
		defaultTier = value.Quality.Default
		if value.Resolution.Supported {
			defaultTier = value.Resolution.Default
		}
	}
	if err := validateImagePresetSelection(value, defaultTier, value.Size.Default); err != nil {
		return fmt.Errorf("默认图片分辨率与宽高比不在已配置的组合中")
	}
	return nil
}

// ValidateVideoCapabilityConfig 校验视频时长、画幅、分辨率和生成方式。
func ValidateVideoCapabilityConfig(value *VideoCapabilityConfig) error {
	if value == nil {
		return fmt.Errorf("请配置视频模型能力参数")
	}
	if value.References.PromptMaxChars < 1 || value.References.PromptMaxChars > 1000000 {
		return fmt.Errorf("提示词最大字符数必须在 1-1000000 之间")
	}
	for name, number := range map[string]int{"最少图片引用数": value.References.MinImages, "最大图片引用数": value.References.MaxImages, "最大视频引用数": value.References.MaxVideos, "最大音频引用数": value.References.MaxAudios} {
		if number < 0 || number > 100 {
			return fmt.Errorf("%s必须在 0-100 之间", name)
		}
	}
	if value.References.MinImages > value.References.MaxImages {
		return fmt.Errorf("最少图片引用数不能超过最大图片引用数")
	}
	if value.References.MaxImageBytes < 0 || value.References.MaxVideoBytes < 0 || value.References.MaxAudioBytes < 0 {
		return fmt.Errorf("引用素材限制不能小于 0")
	}
	if limit := value.References.MaxTotalVideoDuration; limit != nil && (*limit < 0 || int64(*limit) > math.MaxInt64/1000) {
		return fmt.Errorf("参考视频总时长上限无效")
	}
	if limit := value.References.MaxTotalAudioDuration; limit != nil && (*limit < 0 || int64(*limit) > math.MaxInt64/1000) {
		return fmt.Errorf("参考音频总时长上限无效")
	}
	if VideoDurationSupported(value) {
		if err := validateVideoDuration(value.Duration); err != nil {
			return err
		}
	}
	if len(value.Ratios) == 0 {
		if strings.TrimSpace(value.DefaultRatio) != "" {
			return fmt.Errorf("未配置画面比例时不能设置默认比例")
		}
	} else if strings.TrimSpace(value.DefaultRatio) == "" || !containsCapabilityString(value.Ratios, value.DefaultRatio) {
		return fmt.Errorf("默认画面比例必须属于支持值")
	}
	if len(value.Resolutions) == 0 {
		if strings.TrimSpace(value.DefaultResolution) != "" {
			return fmt.Errorf("未配置输出分辨率时不能设置默认分辨率")
		}
	} else if strings.TrimSpace(value.DefaultResolution) == "" || !containsCapabilityString(value.Resolutions, value.DefaultResolution) {
		return fmt.Errorf("默认输出分辨率必须属于支持值")
	}
	if len(value.Operations) == 0 || strings.TrimSpace(value.DefaultOperation) == "" || !containsCapabilityString(value.Operations, value.DefaultOperation) {
		return fmt.Errorf("请至少配置一个生成模式，并选择默认模式")
	}
	if value.OutputFormat != nil {
		if value.OutputFormat.Supported {
			values := make([]string, 0, len(value.OutputFormat.Values))
			seen := make(map[string]bool, len(value.OutputFormat.Values))
			for _, raw := range value.OutputFormat.Values {
				trimmed := strings.ToLower(strings.TrimSpace(raw))
				if trimmed == "" || seen[trimmed] {
					continue
				}
				seen[trimmed] = true
				values = append(values, trimmed)
			}
			if len(values) == 0 {
				return fmt.Errorf("开启视频输出格式时必须至少配置一个格式选项")
			}
			value.OutputFormat.Values = values
			def := strings.ToLower(strings.TrimSpace(value.OutputFormat.Default))
			if def == "" || !containsCapabilityString(values, def) {
				return fmt.Errorf("默认视频输出格式必须属于支持值")
			}
			value.OutputFormat.Default = def
		} else {
			value.OutputFormat.Values = nil
			value.OutputFormat.Default = ""
		}
	}
	if err := validateVideoProcessingConfig(value.Processing, value.Operations); err != nil {
		return err
	}
	return nil
}

func validateVideoProcessingConfig(value *VideoProcessingConfig, operations []string) error {
	if value == nil {
		return nil
	}
	isDepth := containsCapabilityString(operations, "depth") && !containsCapabilityString(operations, "enhance")
	switch strings.TrimSpace(value.FPSPolicy) {
	case VideoProcessingFPSKeepSource:
		value.FPSOptions = nil
	case VideoProcessingFPSUserSelect:
		if isDepth {
			return fmt.Errorf("深度估计视频处理仅支持保持原帧率（keep_source）")
		}
		if len(value.FPSOptions) == 0 || len(value.FPSOptions) > 16 {
			return fmt.Errorf("用户可选帧率时必须配置 1-16 个 fpsOptions")
		}
		seen := make(map[int]struct{}, len(value.FPSOptions))
		for _, fps := range value.FPSOptions {
			if fps < 15 || fps > 120 {
				return fmt.Errorf("视频增强输出帧率仅支持 15-120")
			}
			if _, dup := seen[fps]; dup {
				return fmt.Errorf("视频处理输出帧率选项不能重复")
			}
			seen[fps] = struct{}{}
		}
	case "":
		return fmt.Errorf("请配置视频处理帧率策略")
	default:
		return fmt.Errorf("视频处理帧率策略仅支持 keep_source 或 user_select")
	}
	maxLimit := 180
	if isDepth {
		maxLimit = 600
	}
	if value.MaxSourceSeconds < 0 || value.MaxSourceSeconds > maxLimit {
		return fmt.Errorf("源视频时长上限必须在 0-%d 秒之间", maxLimit)
	}
	return nil
}

func validateVideoDuration(value VideoDurationConfig) error {
	switch value.Selection {
	case "range":
		if value.Min < 1 || value.Max < value.Min || value.Max > 3600 || value.Step < 1 || value.Default < value.Min || value.Default > value.Max || (value.Default-value.Min)%value.Step != 0 {
			return fmt.Errorf("视频时长范围或默认值无效")
		}
	case "enum":
		if len(value.Values) == 0 || len(value.Values) > 100 {
			return fmt.Errorf("视频固定时长至少需要一个选项")
		}
		values := append([]int(nil), value.Values...)
		sort.Ints(values)
		for index, item := range values {
			if item < 1 || item > 3600 || (index > 0 && values[index-1] == item) {
				return fmt.Errorf("视频固定时长选项无效或重复")
			}
		}
		found := false
		for _, item := range values {
			if item == value.Default {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("视频默认时长必须属于固定时长选项")
		}
	default:
		return fmt.Errorf("视频时长选择方式仅支持范围或固定值")
	}
	return nil
}

// ProjectImageParameters 把已解析的图片参数投影回尺寸、分辨率、质量和数量字段。
func ProjectImageParameters(image *ImageCapabilityConfig) {
	if image == nil || image.Parameters == nil {
		return
	}
	image.Quality = ImageQualityConfig{Default: "auto", Values: []string{}}
	image.Resolution = ImageResolutionConfig{Default: "auto", Values: []string{}}
	image.TransparentBackground = VideoBooleanConfig{}
	image.ResolutionUsesQuality = false
	previousMaxOutputs := image.MaxOutputs
	image.MaxOutputs = 1
	sizeEnabled := false
	for _, parameter := range image.Parameters {
		if parameter.Enabled != nil && !*parameter.Enabled {
			continue
		}
		values := make([]string, 0, len(parameter.Values))
		for _, value := range parameter.Values {
			values = append(values, fmt.Sprint(value))
		}
		initial := "auto"
		if parameter.Default != nil {
			initial = fmt.Sprint(parameter.Default)
		} else if len(values) > 0 {
			initial = values[0]
		}
		switch parameter.Name {
		case "size":
			sizeEnabled = true
			image.Size.Parameter = "aspect_ratio"
			pixelValues := false
			for _, value := range values {
				if strings.Contains(value, "x") {
					pixelValues = true
					break
				}
			}
			if parameter.Encoding == "pixels" || pixelValues {
				image.Size.Parameter = "size"
				for _, value := range values {
					if strings.Contains(value, ":") {
						image.Size.Parameter = "aspect_ratio"
						break
					}
				}
			}
			image.Size.Values, image.Size.Default = values, initial
			image.Size.AllowCustom = len(parameter.Values) == 0
		case "imageResolution":
			image.Resolution = ImageResolutionConfig{Supported: true, Values: values, Default: initial}
		case "quality":
			image.Quality = ImageQualityConfig{Supported: true, Values: values, Default: initial}
		case "transparentBackground":
			image.TransparentBackground = VideoBooleanConfig{Supported: true, Default: parameter.Default == true}
		case "count":
			if parameter.Max != nil {
				image.MaxOutputs = int(*parameter.Max)
			} else if previousMaxOutputs > 0 {
				image.MaxOutputs = previousMaxOutputs
			}
		}
	}
	if !sizeEnabled {
		image.Size = ImageSizeConfig{Parameter: "none", Default: "auto", Values: []string{}}
	}
	if sizeEnabled {
		presets := make([]ImageSizePreset, 0, len(image.Size.Presets))
		for _, preset := range image.Size.Presets {
			value := preset.Ratio
			if image.Size.Parameter == "size" {
				value = preset.Size
			}
			if (image.Size.AllowCustom || containsCapabilityString(image.Size.Values, value)) && (!image.Resolution.Supported || len(image.Resolution.Values) == 0 || containsCapabilityString(image.Resolution.Values, preset.Tier)) {
				presets = append(presets, preset)
			}
		}
		image.Size.Presets = presets
	}
}
