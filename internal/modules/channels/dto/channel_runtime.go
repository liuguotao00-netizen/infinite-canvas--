package dto

import mediaconfig "mfncanvas/internal/shared/mediaconfig"

// ChannelRuntime 是渠道跨模块运行时投影（generation/workflows 直接依赖本类型）：
// 只包含执行所需字段，密钥字段 json:"-" 不序列化到响应；BridgeID 等运行字段必须完整投影，避免转换丢失。
type ChannelRuntime struct {
	ID             string                               `json:"id"`
	APIFormat      string                               `json:"apiFormat,omitempty"`
	Name           string                               `json:"name"`
	BaseURL        string                               `json:"baseUrl"`
	APIKey         string                               `json:"-"`
	UploadAPIKey   string                               `json:"-"`
	Models         []string                             `json:"models"`
	BridgeID       string                               `json:"bridgeId,omitempty"`
	RetiredModels  []string                             `json:"retiredModels,omitempty"`
	MediaTransport *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	Timeout        int                                  `json:"timeout"`
	Enabled        bool                                 `json:"enabled"`
	Remark         string                               `json:"remark,omitempty"`
}
