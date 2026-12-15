package service

import (
	"strings"

	"mfncanvas/internal/generation"
)

// protocolVideoOperation 只读 metadata。videoEditOperation 优先于 videoOperation。
func protocolVideoOperation(input generation.Input) string {
	return firstNonEmpty(metadataString(input.Metadata, "videoEditOperation"), metadataString(input.Metadata, "videoOperation"))
}

func videoImageRoleOrDefault(input generation.Input, image generation.Media, fallback string) string {
	if image.Role == "first_frame" || image.Role == "last_frame" {
		return image.Role
	}
	if protocolVideoOperation(input) == "reference_to_video" {
		return "reference_image"
	}
	if id := metadataString(input.Metadata, "videoStartFrameNodeId"); id != "" && image.ID == id {
		return "first_frame"
	}
	if id := metadataString(input.Metadata, "videoEndFrameNodeId"); id != "" && image.ID == id {
		return "last_frame"
	}
	return fallback
}

func metadataString(metadata map[string]interface{}, key string) string {
	if metadata == nil {
		return ""
	}
	value, _ := metadata[key].(string)
	return strings.TrimSpace(value)
}

func parseBool(value string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return true
	case "false":
		return false
	default:
		return fallback
	}
}

func imageParameterSupported(profile *generation.ImageCapabilityConfig, parameter string) bool {
	if profile == nil {
		return true
	}
	if parameter == "response_format" {
		return profile.ResponseFormat.Supported
	}
	return profile.OutputFormat.Supported
}

func configuredImageResponseFormat(profile *generation.ImageCapabilityConfig) string {
	if !imageParameterSupported(profile, "response_format") || profile == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(profile.ResponseFormat.Default)) {
	case "b64_json", "url":
		return strings.ToLower(strings.TrimSpace(profile.ResponseFormat.Default))
	default:
		return ""
	}
}

func grokImageResponseFormat(profile *generation.ImageCapabilityConfig) string {
	if profile == nil {
		return "b64_json"
	}
	if !profile.ResponseFormat.Supported {
		return "url"
	}
	return configuredImageResponseFormat(profile)
}

func normalizePixelSize(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "auto" {
		return ""
	}
	switch value {
	case "1:1":
		return "1024x1024"
	case "3:2":
		return "1536x1024"
	case "2:3":
		return "1024x1536"
	case "4:3":
		return "1360x1024"
	case "3:4":
		return "1024x1360"
	case "16:9":
		return "1824x1024"
	case "9:16":
		return "1024x1824"
	case "21:9":
		return "2352x1008"
	}
	if strings.Contains(value, "x") {
		return value
	}
	return ""
}

func normalizeVideoResolution(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "auto" || value == "medium" || value == "high" {
		return "720p"
	}
	if value == "low" {
		return "480p"
	}
	if strings.EqualFold(value, "4k") {
		return "2160p"
	}
	if strings.EqualFold(value, "2k") {
		return "1440p"
	}
	if strings.HasSuffix(value, "p") {
		return value
	}
	return value + "p"
}

func videoResolutionNameRequest(profile *generation.VideoCapabilityConfig, value string) string {
	requested := strings.ToLower(strings.TrimSpace(value))
	if requested == "" || requested == "auto" || requested == "default" || requested == "medium" || requested == "high" {
		return ""
	}
	if profile == nil || len(profile.Resolutions) == 0 {
		return ""
	}
	candidates := []string{requested, strings.ToLower(normalizeVideoResolution(requested))}
	if requested == "4k" {
		candidates = append(candidates, "2160p")
	}
	if requested == "2160" || requested == "2160p" {
		candidates = append(candidates, "4k")
	}
	for _, supported := range profile.Resolutions {
		for _, candidate := range candidates {
			if strings.EqualFold(strings.TrimSpace(supported), candidate) {
				return strings.TrimSpace(supported)
			}
		}
	}
	return ""
}
