package dto

import (
	"database/sql"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
	"time"
)

// ModelChannel 系统渠道 DTO（对外接口与服务契约，不含持久化标签）。
// API Key 唯一存储在 channel_api_keys，加载时预加载到 Keys 并将首把可用 Key 投影到 APIKey 供向后只读消费。
type ModelChannel struct {
	ID               string          `json:"id"`
	APIFormat        string          `json:"apiFormat,omitempty"`
	Name             string          `json:"name"`
	BaseURL          string          `json:"baseUrl"`
	APIKey           string          `json:"apiKey"`
	KeySelectionMode string          `json:"keySelectionMode,omitempty"`
	Keys             []ChannelAPIKey `json:"-"`
	// Models 是 channel_models 启用行的反规范化缓存，不作为库存写权威。
	Models []string `json:"models"`
	// 以下仅供管理端展示 channel_models 库存统计。
	InventoryModelCount int    `json:"inventoryModelCount,omitempty"`
	EnabledModelCount   int    `json:"enabledModelCount,omitempty"`
	Timeout             int    `json:"timeout"`
	Enabled             bool   `json:"enabled"`
	Remark              string `json:"remark"`
	UploadAPIKey        string `json:"uploadApiKey,omitempty"`
	BridgeID            string `json:"bridgeId,omitempty"`
	// ModelCapabilities 运行时由 channel_models 填充，供 modelsWithCapability 等内部逻辑。
	ModelCapabilities map[string]string `json:"-"`
	// MediaTransport 渠道默认参考素材发送方式（持久化在 model_channels.media_transport_json 列）。
	MediaTransport *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	// MediaTransportJSON 媒体传输配置的落库 JSON，加载时解析为 MediaTransport。
	MediaTransportJSON string       `json:"-"`
	SortOrder          int          `json:"sortOrder"`
	CreatedAt          time.Time    `json:"createdAt"`
	UpdatedAt          time.Time    `json:"updatedAt"`
	DeletedAt          sql.NullTime `json:"-"`
}
