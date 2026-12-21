package dto

import (
	"time"

	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

// ChannelConfig 是 settings 聚合视角下的系统渠道快照。
// settings 模块不能导入 channels/model，渠道模块通过窄端口把模型映射成该 DTO，
// JSON 字段与 model_channels 契约保持一致，避免管理端响应字段漂移。
type ChannelConfig struct {
	ID                  string                               `json:"id"`
	APIFormat           string                               `json:"apiFormat,omitempty"`
	Name                string                               `json:"name"`
	BaseURL             string                               `json:"baseUrl"`
	APIKey              string                               `json:"apiKey"`
	Models              []string                             `json:"models"`
	InventoryModelCount int                                  `json:"inventoryModelCount,omitempty"`
	EnabledModelCount   int                                  `json:"enabledModelCount,omitempty"`
	Timeout             int                                  `json:"timeout"`
	Enabled             bool                                 `json:"enabled"`
	Remark              string                               `json:"remark"`
	UploadAPIKey        string                               `json:"uploadApiKey,omitempty"`
	BridgeID            string                               `json:"bridgeId,omitempty"`
	ModelCapabilities   map[string]string                    `json:"-"`
	RetiredModelsJSON   string                               `json:"-"`
	MediaTransport      *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	RetiredModels       []string                             `json:"retiredModels,omitempty"`
	SortOrder           int                                  `json:"sortOrder"`
	CreatedAt           time.Time                            `json:"createdAt"`
	UpdatedAt           time.Time                            `json:"updatedAt"`
}
