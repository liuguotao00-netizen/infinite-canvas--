package service

import (
	channelsservice "mfncanvas/internal/modules/channels/service"
	"strings"
)

func MetadataString(metadata map[string]interface{}, key string) string {
	if metadata == nil {
		return ""
	}
	value, _ := metadata[key].(string)
	return strings.TrimSpace(value)
}

func ParseBool(value string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true":
		return true
	case "false":
		return false
	default:
		return fallback
	}
}

func imageParameterSupported(profile *channelsservice.ImageCapabilityConfig, parameter string) bool {
	if profile == nil {
		return true
	}
	if parameter == "response_format" {
		return profile.ResponseFormat.Supported
	}
	return profile.OutputFormat.Supported
}

func ConfiguredImageResponseFormat(profile *channelsservice.ImageCapabilityConfig) string {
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

func GrokImageResponseFormat(profile *channelsservice.ImageCapabilityConfig) string {
	if profile == nil {
		return "b64_json"
	}
	if !profile.ResponseFormat.Supported {
		return "url"
	}
	return ConfiguredImageResponseFormat(profile)
}

func NormalizePixelSize(value string) string {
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

// VideoResolutionNameRequest 委托渠道域唯一权威分辨率匹配规则，返回模型声明的原始写法；
// 只把纯数字与 p 后缀视为同一分辨率，严禁 4k/2160p、2k/1440p 互换及 low/medium/high 旧别名。
func VideoResolutionNameRequest(profile *channelsservice.VideoCapabilityConfig, value string) string {
	return channelsservice.MatchVideoResolution(profile, value)
}
