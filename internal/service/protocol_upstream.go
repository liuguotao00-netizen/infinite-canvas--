package service

import "strings"

const (
	upstreamOfficial = "official"
	upstreamRelay    = "relay"
)

func isBuiltInPluginSource(source string) bool {
	switch strings.TrimSpace(source) {
	case "bundled", PluginOriginOfficial, PluginOriginSystem:
		return true
	default:
		return false
	}
}

// protocolUpstreamKind 影策同构：仅内置来源且在官方协议白名单内的才标「官方」，其余为「中转」。
func protocolUpstreamKind(pluginID, source string) string {
	if isBuiltInPluginSource(source) {
		switch pluginID {
		case "adobe-firefly", "agnes-image", "agnes-video-25", "agnes-video-v20", "anthropic-messages",
			"baichuan-chat", "baidu-qianfan-image", "baidu-video", "bfl-flux", "cohere-chat-v2",
			"dashscope-happywan-video", "dashscope-qwen-image", "dashscope-qwen-native", "dashscope-wan-video", "dashscope-wan3-video", "dashscope-wanx-image",
			"deepseek-chat", "doubao-streaming-tts", "google-gemini-generate-content", "google-gemini-image", "google-gemini-veo",
			"ideogram-image", "kimi-chat", "kling-image", "kling-v4-official", "kling-video", "luma-dream-machine",
			"minimax-h3-image", "minimax-hailuo-video-v2", "minimax-image", "minimax-speech", "minimax-text-native", "mistral-chat",
			"openai-audio", "openai-chat-completions", "openai-images", "openai-responses", "openai-videos", "pixverse-video",
			"qianwenai-maas-image", "recraft-image", "runway-image", "runway-video", "stability-image",
			"tencent-hunyuan-image", "tencent-hunyuan-video", "vertex-gemini", "vertex-imagen", "vertex-veo", "vidu-video",
			"volcengine-ark-agent-plan-seedance", "volcengine-ark-agent-plan-seedream", "volcengine-ark-seedance", "volcengine-ark-seedance-25", "volcengine-ark-seedream",
			"volcengine-jimeng-image", "volcengine-jimeng-video", "volcengine-mediakit", "volcengine-mediakit-depth",
			"xai-grok-chat", "xai-grok-images", "xai-video", "yi-chat", "zhipu-cogvideox", "zhipu-cogview", "zhipu-glm-chat":
			return upstreamOfficial
		}
	}
	return upstreamRelay
}
