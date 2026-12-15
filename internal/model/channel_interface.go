package model

import "strings"

// ChannelInterfaceType 与影策渠道协议 ID 一致（声明式 provider / channel_models.protocol）。
type ChannelInterfaceType string

const (
	ChannelInterfaceChatCompletion              ChannelInterfaceType = "chat-completion"
	ChannelInterfaceOpenAIResponse              ChannelInterfaceType = "openai-response"
	ChannelInterfaceClaudeAPI                   ChannelInterfaceType = "claude-api"
	ChannelInterfaceOpenAIImage                 ChannelInterfaceType = "openai-image"
	ChannelInterfaceGrokImage                   ChannelInterfaceType = "grok-image"
	ChannelInterfaceVolcengineArkImage          ChannelInterfaceType = "volcengine-ark-image"
	ChannelInterfaceVolcengineArkAgentPlanImage ChannelInterfaceType = "volcengine-ark-agent-plan-image"
	ChannelInterfaceVolcengineJiMengImage       ChannelInterfaceType = "volcengine-jimeng-image"
	ChannelInterfaceGeminiImage                 ChannelInterfaceType = "gemini-image"
	ChannelInterfaceOpenAIAudio                 ChannelInterfaceType = "openai-audio"
	ChannelInterfaceMiniMaxSpeech               ChannelInterfaceType = "minimax-speech"
	ChannelInterfaceEvoLinkSeedAudio            ChannelInterfaceType = "evolink-seed-audio"
	ChannelInterfaceEvoLinkQwenAudioTTS         ChannelInterfaceType = "evolink-qwen-audio-tts"
	ChannelInterfaceDoubaoStreamingTTS          ChannelInterfaceType = "doubao-streaming-tts"
	ChannelInterfaceAsyncAudio                  ChannelInterfaceType = "async-audio"
	ChannelInterfaceNewAPIVideo                 ChannelInterfaceType = "newapi"
	ChannelInterfaceNewAPIChannel1              ChannelInterfaceType = "newapi-channel-1"
	ChannelInterfaceNewAPIChannel2              ChannelInterfaceType = "newapi-channel-2"
	ChannelInterfaceXAIVideo                    ChannelInterfaceType = "xai-video"
	ChannelInterfaceVolcengineArkVideo          ChannelInterfaceType = "volcengine-ark-video"
	ChannelInterfaceVolcengineArkSeedance25     ChannelInterfaceType = "volcengine-ark-seedance-25"
	ChannelInterfaceVolcengineArkAgentPlanVideo ChannelInterfaceType = "volcengine-ark-agent-plan-video"
	ChannelInterfaceVolcengineJiMengVideo       ChannelInterfaceType = "volcengine-jimeng-video"
	ChannelInterfaceGeminiVeo                   ChannelInterfaceType = "gemini-veo"
	ChannelInterfaceNovitaVideo                 ChannelInterfaceType = "novita-video"
	ChannelInterfaceMiniMaxVideo                ChannelInterfaceType = "minimax-video"
	ChannelInterfaceAgnesVideo                  ChannelInterfaceType = "agnes-video"
	ChannelInterfaceRunningHubImage             ChannelInterfaceType = "runninghub-workflow-image"
	ChannelInterfaceRunningHubVideo             ChannelInterfaceType = "runninghub-workflow-video"
	ChannelInterfaceRunningHubAudio             ChannelInterfaceType = "runninghub-workflow-audio"
	ChannelInterfaceComfyUIImage                ChannelInterfaceType = "comfyui-workflow-image"
	ChannelInterfaceComfyUIVideo                ChannelInterfaceType = "comfyui-workflow-video"
	ChannelInterfaceComfyUIAudio                ChannelInterfaceType = "comfyui-workflow-audio"
)

// IsVolcengineArkImageProtocol 识别官方 Ark 图片与 Agent Plan 图片协议。
func IsVolcengineArkImageProtocol(protocol ChannelInterfaceType) bool {
	return protocol == ChannelInterfaceVolcengineArkImage || protocol == ChannelInterfaceVolcengineArkAgentPlanImage
}

// IsVolcengineArkVideoProtocol 识别官方 Ark 视频、Seedance 2.5 与 Agent Plan 视频协议。
func IsVolcengineArkVideoProtocol(protocol ChannelInterfaceType) bool {
	return protocol == ChannelInterfaceVolcengineArkVideo || protocol == ChannelInterfaceVolcengineArkSeedance25 || protocol == ChannelInterfaceVolcengineArkAgentPlanVideo
}

// IsWorkflowProviderProtocol 报告 channel_models.protocol 是否为 RunningHub / ComfyUI 工作流执行协议。
func IsWorkflowProviderProtocol(protocol string) bool {
	switch ChannelInterfaceType(strings.ToLower(strings.TrimSpace(protocol))) {
	case ChannelInterfaceRunningHubImage, ChannelInterfaceRunningHubVideo, ChannelInterfaceRunningHubAudio,
		ChannelInterfaceComfyUIImage, ChannelInterfaceComfyUIVideo, ChannelInterfaceComfyUIAudio:
		return true
	default:
		return false
	}
}

// WorkflowProviderProtocolForCapability 由供应商与能力拼出工作流执行协议。provider 仅接受 runninghub、comfyui。
func WorkflowProviderProtocolForCapability(provider, capability string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch provider {
	case "runninghub", "comfyui":
	default:
		return ""
	}
	switch capability {
	case "image", "video", "audio":
		return provider + "-workflow-" + capability
	default:
		return ""
	}
}

// WorkflowProviderProtocolCapability 返回工作流协议后缀对应的能力。非工作流协议返回空字符串。
func WorkflowProviderProtocolCapability(protocol string) string {
	if !IsWorkflowProviderProtocol(protocol) {
		return ""
	}
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	switch {
	case strings.HasSuffix(protocol, "-image"):
		return "image"
	case strings.HasSuffix(protocol, "-video"):
		return "video"
	case strings.HasSuffix(protocol, "-audio"):
		return "audio"
	default:
		return ""
	}
}
