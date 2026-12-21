package mediaconfig

// ReferenceMediaTransport 渠道/模型参考素材发送方式（与 generation 合同 JSON 同形）。
type ReferenceMediaTransport struct {
	Image string `json:"image,omitempty"`
	Audio string `json:"audio,omitempty"`
	Video string `json:"video,omitempty"`
}
