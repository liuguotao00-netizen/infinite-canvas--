package service

import (
	"strconv"
	"strings"
)

// DefaultImageCapabilityConfig 按协议给出图片能力默认合同。
// 只按协议 id 精确匹配，不从模型名猜测。
func DefaultImageCapabilityConfig(protocol, modelName string) *ImageCapabilityConfig {
	image := &ImageCapabilityConfig{
		References:            ImageReferenceConfig{PromptMaxChars: 32000, MaxImages: 16, MaxImageBytes: 30 * 1024 * 1024, MaskSupported: true},
		Size:                  ImageSizeConfig{Parameter: "size", Values: defaultImageSizeValues(), Default: "1:1", AllowCustom: true},
		Quality:               ImageQualityConfig{Supported: true, Values: []string{"auto", "low", "medium", "high"}, Default: "auto"},
		TransparentBackground: VideoBooleanConfig{Supported: true, Default: false},
		ResponseFormat:        ParameterSupport{Supported: true, Default: "auto"},
		OutputFormat:          ParameterSupport{Supported: true},
		MaxOutputs:            15,
	}
	switch strings.TrimSpace(protocol) {
	case "openai-image", "agnes-image":
		image.Size.Presets = openAIImageDefaultSizePresets()
	case "dashscope-qwen-image", "qianwenai-maas-image":
		image.References.MaskSupported = false
		presets := dashscopeQwenImagePresets()
		image.Size = ImageSizeConfig{
			Parameter:   "size",
			Values:      presetSizes(presets),
			Default:     "1024x1024",
			AllowCustom: false,
			Presets:     presets,
		}
		image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "1k"}
		image.Quality = ImageQualityConfig{Supported: false, Values: []string{}, Default: "auto"}
		image.TransparentBackground = VideoBooleanConfig{Supported: false, Default: false}
		image.ResponseFormat = ParameterSupport{Supported: false}
		image.OutputFormat = ParameterSupport{Supported: false}
		image.MaxOutputs = 6
	case "dashscope-wanx-image", "recraft-image", "baidu-qianfan-image":
		image.References.MaskSupported = false
		presets := filterImagePresetsByTiers(openAIImageDefaultSizePresets(), "1k", "2k")
		image.Size = ImageSizeConfig{
			Parameter:   "size",
			Values:      presetSizes(presets),
			Default:     "1024x1024",
			AllowCustom: true,
			Presets:     presets,
		}
		image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "1k"}
		image.Quality = ImageQualityConfig{Supported: false, Values: []string{}, Default: "auto"}
		image.TransparentBackground = VideoBooleanConfig{Supported: false, Default: false}
	case "km-kemei-seedream":
		image.References.MaxImages = 10
		image.References.MaskSupported = false
		presets := kemeiSeedreamImagePresets()
		values := make([]string, 0, len(presets))
		for _, preset := range presets {
			values = append(values, preset.Size)
		}
		image.Size = ImageSizeConfig{Parameter: "size", Values: values, Default: "2048x2048", AllowCustom: true, Presets: presets}
		image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "2k"}
		image.Quality = ImageQualityConfig{Supported: false, Values: []string{}, Default: "auto"}
		image.TransparentBackground = VideoBooleanConfig{Supported: false, Default: false}
		image.MaxOutputs = 1
	case "grok-image":
		image.References.MaxImages = 1
		image.References.MaskSupported = false
		image.Size = ImageSizeConfig{Parameter: "aspect_ratio", Values: []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2"}, Default: "1:1", AllowCustom: false}
		image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "2k"}
		image.Quality = ImageQualityConfig{Supported: false, Default: "auto"}
		image.TransparentBackground = VideoBooleanConfig{Supported: false, Default: false}
		image.ResponseFormat = ParameterSupport{Supported: true, Default: "auto"}
		image.OutputFormat = ParameterSupport{Supported: false}
		image.MaxOutputs = 1
	case "volcengine-ark-image", "volcengine-ark-agent-plan-image":
		image.References.MaskSupported = false
		image.Quality.Supported = false
		image.TransparentBackground.Supported = false
		image.ResponseFormat.Supported = false
		image.OutputFormat.Supported = false
		if strings.TrimSpace(protocol) == "volcengine-ark-image" && strings.TrimSpace(modelName) == seedream55Model {
			image.References.MaxImages = 10
			presets := seedream55ImagePresets()
			image.Size = ImageSizeConfig{Parameter: "size", Values: presetSizes(presets), Default: "2048x2048", AllowCustom: true, Presets: presets}
			image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "2k"}
			image.MaxOutputs = 1
		} else {
			presets := openAIImageDefaultSizePresets()
			image.Size = ImageSizeConfig{Parameter: "size", Values: presetSizes(presets), Default: "2048x2048", AllowCustom: true, Presets: presets}
			image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"}
			image.MaxOutputs = 1
		}
	case "volcengine-jimeng-image":
		image.References.MaxImages = 14
		image.References.MaskSupported = false
		image.Quality.Supported = false
		image.TransparentBackground.Supported = false
		image.ResponseFormat.Supported = false
		image.OutputFormat.Supported = false
		presets := openAIImageDefaultSizePresets()
		image.Size = ImageSizeConfig{Parameter: "size", Values: presetSizes(presets), Default: "2048x2048", AllowCustom: true, Presets: presets}
		image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"}
		image.MaxOutputs = 1
	case "gemini-image":
		image.References.MaskSupported = false
		image.Size = ImageSizeConfig{Parameter: "aspect_ratio", Values: []string{"auto", "1:1", "2:3", "3:2", "3:4", "4:3", "9:16", "16:9", "21:9"}, Default: "1:1", AllowCustom: false}
		image.TransparentBackground.Supported = false
		image.ResponseFormat.Supported = false
		image.OutputFormat.Supported = false
		image.MaxOutputs = 4
		image.ResolutionUsesQuality = true
	}
	return image
}

func defaultImageSizeValues() []string {
	return []string{
		"auto", "1:1", "3:2", "2:3", "4:3", "3:4", "16:9", "21:9", "9:16",
		"1024x1024", "1360x1024", "1024x1360", "1536x1024", "1024x1536", "1024x1280", "1280x1024", "2048x878", "1824x1024", "1024x1824",
		"2048x2048", "2304x1728", "1728x2304", "2496x1664", "1664x2496", "1792x2240", "2240x1792", "3136x1344", "2752x1536", "1536x2752",
		"2880x2880", "3264x2448", "2448x3264", "3504x2336", "2336x3504", "2560x3200", "3200x2560", "3808x1632", "3840x2160", "2160x3840",
	}
}

// openAIImageDefaultSizeTable 返回 OpenAI 图像默认尺寸表（只读函数避免包级可变切片）。
func openAIImageDefaultSizeTable() []struct {
	ratio     string
	tierSizes [3]string
} {
	return []struct {
		ratio     string
		tierSizes [3]string
	}{
		{"1:1", [3]string{"1024x1024", "2048x2048", "2880x2880"}},
		{"16:9", [3]string{"1824x1024", "2752x1536", "3840x2160"}},
		{"9:16", [3]string{"1024x1824", "1536x2752", "2160x3840"}},
		{"4:3", [3]string{"1360x1024", "2304x1728", "3264x2448"}},
		{"3:4", [3]string{"1024x1360", "1728x2304", "2448x3264"}},
		{"3:2", [3]string{"1536x1024", "2496x1664", "3504x2336"}},
		{"2:3", [3]string{"1024x1536", "1664x2496", "2336x3504"}},
		{"4:5", [3]string{"1024x1280", "1792x2240", "2560x3200"}},
		{"5:4", [3]string{"1280x1024", "2240x1792", "3200x2560"}},
		{"21:9", [3]string{"2048x878", "3136x1344", "3808x1632"}},
	}
}

func OpenAIImageDefaultSizePresets() []ImageSizePreset {
	return openAIImageDefaultSizePresets()
}

func presetSizes(presets []ImageSizePreset) []string {
	values := make([]string, 0, len(presets))
	seen := make(map[string]struct{}, len(presets))
	for _, preset := range presets {
		if _, exists := seen[preset.Size]; exists || preset.Size == "" {
			continue
		}
		seen[preset.Size] = struct{}{}
		values = append(values, preset.Size)
	}
	return values
}

func filterImagePresetsByTiers(presets []ImageSizePreset, tiers ...string) []ImageSizePreset {
	allowed := make(map[string]struct{}, len(tiers))
	for _, tier := range tiers {
		allowed[strings.ToLower(strings.TrimSpace(tier))] = struct{}{}
	}
	filtered := make([]ImageSizePreset, 0, len(presets))
	for _, preset := range presets {
		if _, ok := allowed[strings.ToLower(strings.TrimSpace(preset.Tier))]; ok {
			filtered = append(filtered, preset)
		}
	}
	return filtered
}

// dashscopeQwenImagePresets 返回阿里百炼 Qwen-Image / Wan 多模态生图官方白名单像素矩阵（1K/2K/4K）。
func dashscopeQwenImagePresets() []ImageSizePreset {
	entries := []struct {
		tier  string
		ratio string
		size  string
	}{
		{"1k", "1:1", "1024x1024"},
		{"1k", "4:3", "1280x960"},
		{"1k", "3:4", "960x1280"},
		{"1k", "16:9", "1536x864"},
		{"1k", "9:16", "864x1536"},
		{"1k", "3:2", "1536x1024"},
		{"1k", "2:3", "1024x1536"},
		{"1k", "4:5", "1024x1280"},
		{"1k", "5:4", "1280x1024"},
		{"2k", "1:1", "2048x2048"},
		{"2k", "4:3", "2304x1728"},
		{"2k", "3:4", "1728x2304"},
		{"2k", "16:9", "2560x1440"},
		{"2k", "9:16", "1440x2560"},
		{"2k", "3:2", "2496x1664"},
		{"2k", "2:3", "1664x2496"},
		{"4k", "1:1", "4096x4096"},
		{"4k", "16:9", "3840x2160"},
		{"4k", "9:16", "2160x3840"},
	}
	presets := make([]ImageSizePreset, 0, len(entries))
	for _, entry := range entries {
		wText, hText, _ := strings.Cut(entry.size, "x")
		w, _ := strconv.Atoi(wText)
		h, _ := strconv.Atoi(hText)
		presets = append(presets, ImageSizePreset{
			Tier:   entry.tier,
			Ratio:  entry.ratio,
			Size:   entry.size,
			Width:  w,
			Height: h,
		})
	}
	return presets
}

func openAIImageDefaultSizePresets() []ImageSizePreset {
	table := openAIImageDefaultSizeTable()
	tiers := []string{"1k", "2k", "4k"}
	presets := make([]ImageSizePreset, 0, len(table)*len(tiers))
	for _, entry := range table {
		for index, tier := range tiers {
			size := entry.tierSizes[index]
			widthText, heightText, found := strings.Cut(size, "x")
			width, widthErr := strconv.Atoi(widthText)
			height, heightErr := strconv.Atoi(heightText)
			if !found || widthErr != nil || heightErr != nil {
				continue
			}
			presets = append(presets, ImageSizePreset{Tier: tier, Ratio: entry.ratio, Size: size, Width: width, Height: height})
		}
	}
	return presets
}

func kemeiSeedreamImagePresets() []ImageSizePreset {
	ratios := []string{"1:1", "4:3", "3:4", "16:9", "9:16", "3:2", "2:3", "21:9"}
	tiers := []struct {
		name  string
		sizes []string
	}{
		{"1k", []string{"1024x1024", "1152x864", "864x1152", "1424x800", "800x1424", "1248x832", "832x1248", "1568x672"}},
		{"2k", []string{"2048x2048", "2368x1776", "1776x2368", "2816x1584", "1584x2816", "2496x1664", "1664x2496", "3136x1344"}},
	}
	result := make([]ImageSizePreset, 0, 24)
	for _, tier := range tiers {
		for index, size := range tier.sizes {
			widthText, heightText, _ := strings.Cut(size, "x")
			width, _ := strconv.Atoi(widthText)
			height, _ := strconv.Atoi(heightText)
			result = append(result, ImageSizePreset{Tier: tier.name, Ratio: ratios[index], Width: width, Height: height, Size: size})
		}
	}
	return result
}

const seedream55Model = "doubao-seedream-5-5-261028"

func seedream55ImagePresets() []ImageSizePreset {
	rows := []struct {
		ratio string
		sizes [3]string
	}{
		{"1:1", [3]string{"1024x1024", "1536x1536", "2048x2048"}},
		{"4:3", [3]string{"1152x864", "1792x1344", "2368x1776"}},
		{"3:4", [3]string{"864x1152", "1344x1792", "1776x2368"}},
		{"16:9", [3]string{"1424x800", "2048x1152", "2816x1584"}},
		{"9:16", [3]string{"800x1424", "1152x2048", "1584x2816"}},
		{"3:2", [3]string{"1248x832", "1872x1248", "2496x1664"}},
		{"2:3", [3]string{"832x1248", "1248x1872", "1664x2496"}},
		{"21:9", [3]string{"1568x672", "2352x1008", "3136x1344"}},
	}
	result := make([]ImageSizePreset, 0, len(rows)*2)
	for _, row := range rows {
		for index, tier := range []string{"1k", "2k"} {
			size := row.sizes[0]
			if index == 1 {
				size = row.sizes[2]
			}
			widthText, heightText, _ := strings.Cut(size, "x")
			width, _ := strconv.Atoi(widthText)
			height, _ := strconv.Atoi(heightText)
			result = append(result, ImageSizePreset{Tier: tier, Ratio: row.ratio, Size: size, Width: width, Height: height})
		}
	}
	return result
}

func defaultVideoCapability() *VideoCapabilityConfig {
	return &VideoCapabilityConfig{
		References:        VideoReferenceConfig{PromptMaxChars: 8000, MaxImages: 9, MaxImageBytes: 30 * 1024 * 1024},
		Duration:          VideoDurationConfig{Selection: "range", Min: 1, Max: 15, Step: 1, Default: 6},
		Ratios:            []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"},
		DefaultRatio:      "16:9",
		Resolutions:       []string{"480p", "720p", "1080p", "1440p", "2160p"},
		DefaultResolution: "720p",
		GenerateAudio:     VideoBooleanConfig{Supported: false, Default: false},
		Watermark:         VideoBooleanConfig{Supported: false, Default: false},
		Operations:        []string{"text_to_video", "image_to_video"},
		DefaultOperation:  "text_to_video",
	}
}

func applyExactVideoProtocolDefault(video *VideoCapabilityConfig, protocol string) {
	if video == nil {
		return
	}
	protocol = strings.TrimSpace(protocol)
	switch protocol {
	case "volcengine-jimeng-video":
		video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{5, 10}, Default: 5}
		video.Resolutions = []string{"720p"}
	case "gemini-veo":
		video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{4, 6, 8}, Default: 6}
		video.Resolutions = []string{"720p", "1080p"}
	case "wenew-h3-video":
		video.Operations = append(video.Operations, "reference_to_video")
		video.References.MaxImages = 9
		video.References.MaxAudios = 3
		video.References.MaxAudioBytes = 15 * 1024 * 1024
		video.References.MaxTotalAudioDuration = intPtr(15)
		video.Duration = VideoDurationConfig{Selection: "range", Min: 4, Max: 15, Step: 1, Default: 5}
		video.Ratios = []string{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
		video.DefaultRatio = "16:9"
		video.Resolutions = []string{"768p", "1080p"}
		video.DefaultResolution = "768p"
		video.GenerateAudio = VideoBooleanConfig{}
		video.Watermark = VideoBooleanConfig{}
	case "volcengine-ark-video", "volcengine-ark-agent-plan-video":
		video.Operations = append(video.Operations, "reference_to_video")
		video.References.MaxVideos, video.References.MaxAudios = 3, 3
		video.References.MaxVideoBytes, video.References.MaxAudioBytes = 200*1024*1024, 15*1024*1024
		video.References.MaxTotalVideoDuration, video.References.MaxTotalAudioDuration = intPtr(15), intPtr(15)
		video.References.DisallowsAudioWithoutVisual = true
		video.Duration = VideoDurationConfig{Selection: "range", Min: 1, Max: 15, Step: 1, Default: 5}
		video.Ratios = []string{"adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
		video.GenerateAudio = VideoBooleanConfig{Supported: true, Default: true}
		video.Watermark = VideoBooleanConfig{Supported: true, Default: false}
		video.CameraFixed = VideoBooleanConfig{Supported: true, Default: false}
		video.ReturnLastFrame = VideoBooleanConfig{Supported: true, Default: false}
		video.Resolutions = []string{"480p", "720p", "1080p"}
	case "volcengine-ark-seedance-25", "haryai-video", "dashscope-happywan-video":
		video.GenerateAudio = VideoBooleanConfig{Supported: true, Default: true}
		video.Watermark = VideoBooleanConfig{Supported: true, Default: false}
		video.ReturnLastFrame = VideoBooleanConfig{Supported: true, Default: false}
		video.OutputFormat = &VideoOutputFormatConfig{Supported: true, Values: []string{"mp4", "mov"}, Default: "mp4"}
	case "newapi-channel-1", "newapi-channel-2":
		video.References.MaxVideos, video.References.MaxAudios = 3, 3
		video.References.MaxVideoBytes, video.References.MaxAudioBytes = 200*1024*1024, 15*1024*1024
		video.GenerateAudio = VideoBooleanConfig{Supported: true, Default: true}
		if protocol == "newapi-channel-1" {
			video.Resolutions = []string{"480p", "720p", "1080p"}
			video.PromptExtend = VideoBooleanConfig{Supported: true, Default: false}
		}
	case "newapi":
		video.References.MaxImages = 1
	case "dashscope-wan3-video", "dashscope-wan-video", "coolhs-wan3-relay":
		video.GenerateAudio = VideoBooleanConfig{Supported: true, Default: true}
		video.PromptExtend = VideoBooleanConfig{Supported: true, Default: true}
	case "novita-video":
		video.References.MaxImages, video.References.MaxImageBytes = 1, 10*1024*1024
		video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{5, 10}, Default: 5}
		video.Ratios = []string{"16:9", "9:16", "1:1"}
		video.Resolutions = []string{"1080p"}
		video.DefaultResolution = "1080p"
	case "minimax-video", "metaso-h3":
		video.Operations = append(video.Operations, "reference_to_video")
		video.PromptExtend = VideoBooleanConfig{Supported: true, Default: true}
		video.References.MaxImages = 9
		video.References.MaxImageBytes = 30 * 1024 * 1024
		video.References.MaxVideos = 3
		video.References.MaxVideoBytes = 50 * 1024 * 1024
		video.References.MaxAudios = 3
		video.References.MaxAudioBytes = 15 * 1024 * 1024
		video.Duration = VideoDurationConfig{Selection: "enum", Values: []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30}, Default: 5}
		video.Ratios = []string{"adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}
		video.DefaultRatio = "16:9"
		video.Resolutions = []string{"768P", "2K"}
		video.DefaultResolution = "768P"
		video.Watermark = VideoBooleanConfig{Supported: true, Default: false}
	}
}

func intPtr(value int) *int { return &value }
