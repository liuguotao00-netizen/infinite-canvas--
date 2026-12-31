package dto

import "time"

// GenerationImageCompressPolicy 控制发往上游前的参考图自动内存压缩策略（绝不修改用户原图资源）。
type GenerationImageCompressPolicy struct {
	Enabled       bool `json:"enabled"`
	MinTriggerKB  int  `json:"minTriggerKB"`
	MaxLongSidePx int  `json:"maxLongSidePx"`
	JPEGQuality   int  `json:"jpegQuality"`
}

// GenerationModerationPolicy 控制生成请求进入计费预占前的内容合规审核策略。
type GenerationModerationPolicy struct {
	Enabled           bool     `json:"enabled"`
	BlockedKeywords   []string `json:"blockedKeywords"`
	RemoteEnabled     bool     `json:"remoteEnabled"`
	RemoteEndpointURL string   `json:"remoteEndpointUrl"`
	// RemoteAPIKey 仅用于保存写入与内部解密执行；所有管理端响应均固定置空并通过 RemoteAPIKeySet 表达状态。
	RemoteAPIKey      string   `json:"remoteApiKey,omitempty"`
	RemoteAPIKeySet   bool     `json:"remoteApiKeySet"`
	ClearRemoteAPIKey bool     `json:"clearRemoteApiKey,omitempty"`
	RemoteModel       string   `json:"remoteModel"`
	CheckImages       bool     `json:"checkImages"`
	BlockedCategories []string `json:"blockedCategories"`
	TimeoutSeconds    int      `json:"timeoutSeconds"`
	FailOpen          bool     `json:"failOpen"`
}

// GenerationPolicySetting 是归属 generation 模块自治的生成前置安全与图像预处理策略。
type GenerationPolicySetting struct {
	ImageCompress GenerationImageCompressPolicy `json:"imageCompress"`
	Moderation    GenerationModerationPolicy    `json:"moderation"`
	UpdatedBy     string                        `json:"updatedBy,omitempty"`
	UpdatedAt     *time.Time                    `json:"updatedAt,omitempty"`
}
