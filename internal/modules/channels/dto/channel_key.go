package dto

import "time"

// 渠道多 Key 池分发模式与单 Key 状态常量。
const (
	KeySelectionModeRoundRobin = "round_robin"
	KeySelectionModeRandom     = "random"

	ChannelKeyStatusActive       = "active"
	ChannelKeyStatusDisabled     = "disabled"
	ChannelKeyStatusAutoDisabled = "auto_disabled"

	// 自动停用结构化枚举，替代用中文 DisabledReason 子串做业务分支判定。
	ChannelKeyDisabledCodeAuthInvalid  = "auth_invalid"
	ChannelKeyDisabledCodeQuotaKeyword = "quota_keyword"

	ChannelProbeModePassiveRecovery = "passive_recovery"
	ChannelProbeModeScheduledAll    = "scheduled_all"
)

// ChannelAPIKey 渠道密钥池跨层契约（零 gorm tag；APIKey 绝不序列化到 HTTP JSON）。
type ChannelAPIKey struct {
	ID                 string     `json:"id"`
	ChannelID          string     `json:"channelId"`
	Name               string     `json:"name"`
	MaskedKey          string     `json:"maskedKey"`
	APIKey             string     `json:"-"`
	Status             string     `json:"status"`
	DisabledCode       string     `json:"disabledCode,omitempty"`
	DisabledReason     string     `json:"disabledReason,omitempty"`
	DisabledAt         *time.Time `json:"disabledAt,omitempty"`
	LastCheckedAt      *time.Time `json:"lastCheckedAt,omitempty"`
	LastProbeOK        bool       `json:"lastProbeOk"`
	LastProbeLatencyMs int64      `json:"lastProbeLatencyMs"`
	LastError          string     `json:"lastError,omitempty"`
	SortOrder          int        `json:"sortOrder"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

// AdminChannelKeyView 管理端脱敏单 Key 视图（附加实时熔断冷却剩余秒数，永远不返回明文）。
type AdminChannelKeyView struct {
	ID                      string     `json:"id"`
	ChannelID               string     `json:"channelId"`
	Name                    string     `json:"name"`
	MaskedKey               string     `json:"maskedKey"`
	Status                  string     `json:"status"`
	DisabledCode            string     `json:"disabledCode,omitempty"`
	DisabledReason          string     `json:"disabledReason,omitempty"`
	DisabledAt              *time.Time `json:"disabledAt,omitempty"`
	CoolingRemainingSeconds int64      `json:"coolingRemainingSeconds"`
	LastCheckedAt           *time.Time `json:"lastCheckedAt,omitempty"`
	LastProbeOK             bool       `json:"lastProbeOk"`
	LastProbeLatencyMs      int64      `json:"lastProbeLatencyMs"`
	LastError               string     `json:"lastError,omitempty"`
	SortOrder               int        `json:"sortOrder"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
}

// ChannelKeyPoolSummary 单渠道密钥池健康聚合摘要，供渠道列表页与编辑抽屉展示。
type ChannelKeyPoolSummary struct {
	TotalKeys        int        `json:"totalKeys"`
	ActiveKeys       int        `json:"activeKeys"`
	HealthyKeys      int        `json:"healthyKeys"`
	CoolingKeys      int        `json:"coolingKeys"`
	AutoDisabledKeys int        `json:"autoDisabledKeys"`
	DisabledKeys     int        `json:"disabledKeys"`
	LastCheckedAt    *time.Time `json:"lastCheckedAt,omitempty"`
}

// ChannelKeyBatchCreateInput 单渠道新增或批量导入 API Key 的管理端请求入参。
type ChannelKeyBatchCreateInput struct {
	Name    string   `json:"name,omitempty"`
	APIKeys []string `json:"apiKeys,omitempty"`
	RawText string   `json:"rawText,omitempty"`
}

// ChannelKeyUpdateInput 单把 Key 备注或启停状态更新入参。
type ChannelKeyUpdateInput struct {
	Name   *string `json:"name,omitempty"`
	Status *string `json:"status,omitempty"` // "active" 或 "disabled"
}

// ChannelKeyPoolResponse 单渠道 Key 池列表响应。
type ChannelKeyPoolResponse struct {
	ChannelID        string                `json:"channelId"`
	KeySelectionMode string                `json:"keySelectionMode"`
	Summary          ChannelKeyPoolSummary `json:"summary"`
	Keys             []AdminChannelKeyView `json:"keys"`
}

// ChannelMonitorRunRequest 手动触发全站渠道巡检的入参。
type ChannelMonitorRunRequest struct {
	Mode string `json:"mode"` // "probe" | "all"
}

// ChannelMonitorRunSummary 单次手动/自动巡检执行统计。
type ChannelMonitorRunSummary struct {
	Mode          string    `json:"mode"`
	ChannelsCount int       `json:"channelsCount"`
	ProbedKeys    int       `json:"probedKeys"`
	RecoveredKeys int       `json:"recoveredKeys"`
	DisabledKeys  int       `json:"disabledKeys"`
	FinishedAt    time.Time `json:"finishedAt"`
}
