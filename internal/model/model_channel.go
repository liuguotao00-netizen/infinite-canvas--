package model

import (
	"time"

	"gorm.io/gorm"
)

// ModelChannel 系统渠道（表 model_channels；影策硬切真相源，不再进 settings JSON）。
// 模型渠道用 APIFormat 拉上游目录。执行协议只写在 channel_models.protocol（注册表 providerId 或工作流协议，如 runninghub-workflow-image）。
type ModelChannel struct {
	ID        string `json:"id" gorm:"primaryKey;size:64"`
	APIFormat string `json:"apiFormat,omitempty" gorm:"size:24"`
	Name      string `json:"name" gorm:"size:160"`
	BaseURL   string `json:"baseUrl" gorm:"size:512"`
	APIKey    string `json:"apiKey" gorm:"type:text"`
	// Models 是 channel_models 启用行的反规范化缓存，不作为库存写权威。
	Models []string `json:"models" gorm:"serializer:json;type:text"`
	// 以下仅供管理端展示 channel_models 库存统计，不落库。
	InventoryModelCount int               `json:"inventoryModelCount,omitempty" gorm:"-"`
	EnabledModelCount   int               `json:"enabledModelCount,omitempty" gorm:"-"`
	Timeout             int               `json:"timeout"`
	Enabled             bool              `json:"enabled" gorm:"index"`
	Remark              string            `json:"remark" gorm:"size:500"`
	UploadAPIKey        string            `json:"uploadApiKey,omitempty" gorm:"type:text"`
	BridgeID            string            `json:"bridgeId,omitempty" gorm:"size:64"`
	ComfyURL            string            `json:"comfyUrl,omitempty" gorm:"size:512"`
	WorkflowDir         string            `json:"workflowDir,omitempty" gorm:"size:512"`
	// ModelCapabilities 运行时由 channel_models 填充，供 modelsWithCapability 等内部逻辑；不落库。
	ModelCapabilities map[string]string `json:"-" gorm:"-"`
	// RetiredModelsJSON 已被吸收/退役的上游 SKU，fetch/import 时跳过，防止重复建行。
	RetiredModelsJSON string         `json:"retiredModels,omitempty" gorm:"type:text"`
	// MediaTransport 渠道默认参考素材发送方式（持久化在 settings，不落 model_channels 表）。
	MediaTransport *ReferenceMediaTransport `json:"mediaTransport,omitempty" gorm:"-"`
	// RetiredModels 由 RetiredModelsJSON 解析，供管理端展示。
	RetiredModels []string `json:"retiredModels,omitempty" gorm:"-"`
	SortOrder         int            `json:"sortOrder" gorm:"not null;default:0"`
	CreatedAt         time.Time      `json:"createdAt"`
	UpdatedAt         time.Time      `json:"updatedAt"`
	DeletedAt         gorm.DeletedAt `json:"-" gorm:"index"`
}
