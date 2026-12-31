package dto

import "encoding/json"

// DirectVoiceDesignRequest 是 MiniMax 同步文字设计音色的规范请求（走 generation 统一计费）。
type DirectVoiceDesignRequest struct {
	Model          string `json:"model"`
	ChannelID      string `json:"channelId,omitempty"`
	LogicalModelID string `json:"logicalModelId,omitempty"`
	Prompt         string `json:"prompt"`
	PreviewText    string `json:"previewText,omitempty"`
	VoiceID        string `json:"voiceId,omitempty"`
	AigcWatermark  bool   `json:"aigcWatermark,omitempty"`
}

// DirectVoiceCloneRequest 是 MiniMax 同步声音快速复刻的规范请求（走 generation 统一计费）。
// 支持直接传上游 fileId 或站内参考音频资源键 sampleResourceKey（服务端用同一把渠道 API Key 先上传 /v1/files/upload 再复刻）；
// voiceId 可选，留空时由服务端自动生成 vc_<uuid>。
type DirectVoiceCloneRequest struct {
	Model                   string `json:"model"`
	ChannelID               string `json:"channelId,omitempty"`
	LogicalModelID          string `json:"logicalModelId,omitempty"`
	FileID                  string `json:"fileId,omitempty"`
	SampleResourceKey       string `json:"sampleResourceKey,omitempty"`
	VoiceID                 string `json:"voiceId,omitempty"`
	Text                    string `json:"text,omitempty"`
	NeedNoiseReduction      bool   `json:"needNoiseReduction,omitempty"`
	NeedVolumeNormalization bool   `json:"needVolumeNormalization,omitempty"`
}

// DirectVoiceStudioResult 是音色设计/复刻的同步执行结果（原始上游 JSON + 关联账单 ID）。
type DirectVoiceStudioResult struct {
	BillingOrderID string
	RawPayload     json.RawMessage
}
