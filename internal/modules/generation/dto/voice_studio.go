package dto

import "encoding/json"

// DirectVoiceDesignRequest 是 MiniMax 同步文字设计音色的规范请求（走 generation 统一计费）。
type DirectVoiceDesignRequest struct {
	Model         string `json:"model"`
	ChannelID     string `json:"channelId,omitempty"`
	Prompt        string `json:"prompt"`
	PreviewText   string `json:"previewText,omitempty"`
	VoiceID       string `json:"voiceId,omitempty"`
	AigcWatermark bool   `json:"aigcWatermark,omitempty"`
}

// DirectVoiceCloneRequest 是 MiniMax 同步声音快速复刻的规范请求（走 generation 统一计费）。
type DirectVoiceCloneRequest struct {
	Model                   string `json:"model"`
	ChannelID               string `json:"channelId,omitempty"`
	FileID                  string `json:"fileId"`
	VoiceID                 string `json:"voiceId"`
	Text                    string `json:"text,omitempty"`
	NeedNoiseReduction      bool   `json:"needNoiseReduction,omitempty"`
	NeedVolumeNormalization bool   `json:"needVolumeNormalization,omitempty"`
}

// DirectVoiceStudioResult 是音色设计/复刻的同步执行结果（原始上游 JSON + 关联账单 ID）。
type DirectVoiceStudioResult struct {
	BillingOrderID string
	RawPayload     json.RawMessage
}
