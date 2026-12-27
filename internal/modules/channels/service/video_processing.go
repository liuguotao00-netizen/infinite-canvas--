package service

import (
	"mfncanvas/internal/platform/kernel"

	"fmt"
	"math"
	"strings"
)

const videoProcessingMetadataKey = "videoProcessing"

func ApplyVideoProcessingAdmission(input map[string]any, config map[string]any, profile *ModelCapabilityConfig) error {
	if profile == nil || profile.Video == nil || profile.Video.Processing == nil {
		if metadata, ok := input["metadata"].(map[string]any); ok {
			delete(metadata, videoProcessingMetadataKey)
		}
		return nil
	}
	processing := profile.Video.Processing
	metadata, _ := input["metadata"].(map[string]any)
	if metadata != nil {
		delete(metadata, videoProcessingMetadataKey)
	}
	videos, _ := input["referenceVideos"].([]any)
	if len(videos) != 1 {
		return kernel.BadRequest("视频处理需要且只能提交一个源视频")
	}
	if images, _ := input["referenceImages"].([]any); len(images) > 0 {
		return kernel.BadRequest("视频处理不接受参考图片")
	}
	if audios, _ := input["referenceAudios"].([]any); len(audios) > 0 {
		return kernel.BadRequest("视频处理不接受参考音频")
	}
	source, _ := videos[0].(map[string]any)
	if source == nil {
		return kernel.BadRequest("源视频引用格式无效")
	}
	durationMs := mediaDurationMs(source)
	if durationMs <= 0 {
		return kernel.BadRequest("无法读取源视频时长，请重新上传后再试")
	}
	maxSeconds := videoProcessingMaxSourceSeconds(profile.Video)
	if durationMs > int64(maxSeconds)*1000 {
		return kernel.BadRequest(fmt.Sprintf("源视频时长超过 %d 秒上限，请先截取片段后再处理", maxSeconds))
	}
	width, height := mediaInt(source, "width"), mediaInt(source, "height")
	isDepth := strings.TrimSpace(profile.Video.DefaultOperation) == VideoProcessingOperationDepth
	if !isDepth {
		if err := validateVideoProcessingSourceSize(width, height); err != nil {
			return err
		}
	}
	seconds := int((durationMs + 999) / 1000)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	protocolID := strings.TrimSpace(configVideoProcessingProtocol(config))
	allOptions, _ := metadata["providerOptions"].(map[string]any)
	if allOptions == nil {
		allOptions = map[string]any{}
	}
	options, _ := allOptions[protocolID].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	band := ""
	if isDepth {
		// 深度处理只接受固定档，不向上游透传增强参数。
		options = map[string]any{}
		delete(config, "vquality")
		delete(config, "fpsBand")
	} else {
		var err error
		band, err = normalizeVideoProcessingOptions(processing, options)
		if err != nil {
			return err
		}
	}
	// 只保留当前协议命名空间，避免其它插件字段漂入上游请求。
	if protocolID != "" {
		metadata["providerOptions"] = map[string]any{protocolID: options}
	} else {
		metadata["providerOptions"] = map[string]any{}
	}
	metadata[videoProcessingMetadataKey] = true
	metadata["videoEditOperation"] = profile.Video.DefaultOperation
	config["videoSeconds"] = fmt.Sprint(seconds)
	if band != "" {
		config["fpsBand"] = band
	} else {
		delete(config, "fpsBand")
	}
	for _, key := range []string{"size", "videoGenerateAudio", "videoWatermark"} {
		delete(config, key)
	}
	if capabilityOptions, ok := input["capabilityOptions"].(map[string]any); ok {
		for _, key := range []string{"size", "videoGenerateAudio", "videoWatermark"} {
			delete(capabilityOptions, key)
		}
		capabilityOptions["videoSeconds"] = seconds
		if band != "" {
			capabilityOptions["fpsBand"] = band
		} else {
			delete(capabilityOptions, "fpsBand")
		}
		if isDepth {
			delete(capabilityOptions, "vquality")
			delete(capabilityOptions, "fpsBand")
		}
	}
	source["durationMs"] = durationMs
	return nil
}

func configVideoProcessingProtocol(config map[string]any) string {
	if config == nil {
		return ""
	}
	value, _ := config["interfaceType"].(string)
	return value
}

func videoProcessingMaxSourceSeconds(profile *VideoCapabilityConfig) int {
	if profile.Processing != nil && profile.Processing.MaxSourceSeconds > 0 {
		return profile.Processing.MaxSourceSeconds
	}
	if strings.TrimSpace(profile.DefaultOperation) == VideoProcessingOperationDepth {
		return MediaKitDepthMaxSourceSeconds
	}
	return DefaultVideoProcessingMaxSourceSeconds
}

func validateVideoProcessingSourceSize(width, height int) error {
	if width <= 0 || height <= 0 {
		return nil
	}
	short, long := min(width, height), max(width, height)
	if short < 360 || short > 1080 || long > 1920 {
		return kernel.BadRequest(fmt.Sprintf("源视频分辨率 %dx%d 不受支持：短边需在 360-1080、长边不超过 1920", width, height))
	}
	return nil
}

func normalizeVideoProcessingOptions(processing *VideoProcessingConfig, options map[string]any) (string, error) {
	band := "le30"
	switch strings.TrimSpace(processing.FPSPolicy) {
	case VideoProcessingFPSKeepSource:
		delete(options, "fps")
	case VideoProcessingFPSUserSelect:
		fps, ok := NumericScalar(options["fps"])
		if !ok || fps != math.Trunc(fps) || !containsInt(processing.FPSOptions, int(fps)) {
			if bandValue := strings.TrimSpace(fmt.Sprint(options["fpsBand"])); bandValue == "le30" || bandValue == "le60" || bandValue == "le120" {
				return bandValue, nil
			}
			return "", kernel.BadRequest("请选择后台允许的输出帧率")
		}
		options["fps"] = int(fps)
		band = videoFPSBand(fps)
	default:
		return "", kernel.BadRequest("视频处理帧率策略无效，请联系管理员")
	}
	if raw, exists := options["bitrate_level"]; exists && raw != nil && strings.TrimSpace(fmt.Sprint(raw)) != "" {
		level := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
		if level != "low" && level != "medium" && level != "high" {
			return "", kernel.BadRequest("码率档位仅支持 low、medium、high")
		}
		options["bitrate_level"] = level
	} else {
		delete(options, "bitrate_level")
	}
	if raw, exists := options["bitrate"]; exists && raw != nil && strings.TrimSpace(fmt.Sprint(raw)) != "" {
		bitrate, ok := NumericScalar(raw)
		if !ok || bitrate != math.Trunc(bitrate) || bitrate < 10 || bitrate > 150000 {
			return "", kernel.BadRequest("精确码率需为 10-150000 之间的整数（kbps）")
		}
		options["bitrate"] = int(bitrate)
	} else {
		delete(options, "bitrate")
	}
	for key := range options {
		switch key {
		case "fps", "bitrate_level", "bitrate":
		default:
			delete(options, key)
		}
	}
	return band, nil
}

func videoFPSBand(fps float64) string {
	switch {
	case fps <= 0:
		return ""
	case fps <= 30:
		return "le30"
	case fps <= 60:
		return "le60"
	default:
		return "le120"
	}
}

func mediaDurationMs(source map[string]any) int64 {
	if value, ok := NumericScalar(source["durationMs"]); ok && value > 0 {
		return int64(math.Ceil(value))
	}
	if value, ok := NumericScalar(source["duration_ms"]); ok && value > 0 {
		return int64(math.Ceil(value))
	}
	return 0
}

func mediaInt(source map[string]any, key string) int {
	value, ok := NumericScalar(source[key])
	if !ok {
		return 0
	}
	return int(value)
}
