package dto

import "time"

// StatusCodeCircuitRule 描述一条基于上游 HTTP 状态码区间的熔断规则。
type StatusCodeCircuitRule struct {
	StartCode  int    `json:"startCode"`
	EndCode    int    `json:"endCode"`
	Scope      string `json:"scope"`      // "channel" 或 "channel_model"
	TTLSeconds int    `json:"ttlSeconds"` // 熔断持续秒数
}

// RoutePolicy 定义逻辑模型选路亲和性、上游故障熔断与渠道自动巡检策略（零 gorm tag 跨层契约）。
type RoutePolicy struct {
	// 会话渠道亲和性配置（提升 Prompt Cache 命中率）。
	AffinityEnabled         bool `json:"affinityEnabled"`
	AffinityTTLSeconds      int  `json:"affinityTtlSeconds"`
	AffinitySwitchOnSuccess bool `json:"affinitySwitchOnSuccess"`

	// 确认未受理时的无感切线最大尝试次数（含首次尝试，范围 1..5）。
	MaxFailoverAttempts int `json:"maxFailoverAttempts"`

	// 上游 HTTP 状态码区间熔断规则与 429 Retry-After 上限。
	StatusCodeRules        []StatusCodeCircuitRule `json:"statusCodeRules"`
	RateLimitMaxTTLSeconds int                     `json:"rateLimitMaxTtlSeconds"`

	// 上游报错正文关键词熔断规则（自动摘除返回 400/500/200 夹带欠费或封号文案的渠道）。
	KeywordCircuitEnabled    bool     `json:"keywordCircuitEnabled"`
	KeywordCircuitScope      string   `json:"keywordCircuitScope"` // "channel" 或 "channel_model"
	KeywordCircuitTTLSeconds int      `json:"keywordCircuitTtlSeconds"`
	BlockedErrorKeywords     []string `json:"blockedErrorKeywords"`

	// 渠道自动巡检与被动恢复配置（归属 channels 模块自治）。
	MonitorEnabled         bool   `json:"monitorEnabled"`
	MonitorIntervalMinutes int    `json:"monitorIntervalMinutes"`
	MonitorConcurrency     int    `json:"monitorConcurrency"`
	ProbeMode              string `json:"probeMode"` // "passive_recovery" 或 "scheduled_all"
	AutoDisableInvalidKey  bool   `json:"autoDisableInvalidKey"`

	LastMonitorRunAt *time.Time `json:"lastMonitorRunAt,omitempty"`
	UpdatedBy        string     `json:"updatedBy,omitempty"`
	UpdatedAt        *time.Time `json:"updatedAt,omitempty"`
}
