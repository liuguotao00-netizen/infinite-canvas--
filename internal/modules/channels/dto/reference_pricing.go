package dto

// ReferencePricingQuery 是管理端查询官方参考基准价的入参。
type ReferencePricingQuery struct {
	Capability       string `json:"capability"`
	ModelKey         string `json:"modelKey"`
	ProviderModelKey string `json:"providerModelKey"`
	Protocol         string `json:"protocol,omitempty"`
}

// ReferencePriceTier 表示单条官方参考成本价档，字段与前端模型定价表单一一对应。
// 按 Token 计费时输入/输出/缓存成本均为“每百万 Token 价格”（单位：Currency）。
type ReferencePriceTier struct {
	Name                string            `json:"name"`
	Selector            map[string]string `json:"selector,omitempty"`
	BillingMode         string            `json:"billingMode"` // per_call / per_second / per_token
	Currency            string            `json:"currency"`    // USD / CNY
	UnitCost            float64           `json:"unitCost,omitempty"`
	InputTokenCost      float64           `json:"inputTokenCost,omitempty"`
	OutputTokenCost     float64           `json:"outputTokenCost,omitempty"`
	CachedTokenCost     float64           `json:"cachedTokenCost,omitempty"`
	CacheWriteTokenCost float64           `json:"cacheWriteTokenCost,omitempty"`
	Note                string            `json:"note,omitempty"`
}

// ReferencePricingCandidate 是未精确命中时返回的候选模型摘要，方便管理员手动点选。
type ReferencePricingCandidate struct {
	ModelID      string `json:"modelId"`
	ProviderName string `json:"providerName"`
	Capability   string `json:"capability"`
	Currency     string `json:"currency"`
	Source       string `json:"source"`
}

// ReferencePricingResult 是官方参考基准价匹配结果。
type ReferencePricingResult struct {
	Matched        bool                        `json:"matched"`
	Source         string                      `json:"source,omitempty"`      // models_dev / builtin_official
	SourceLabel    string                      `json:"sourceLabel,omitempty"` // 中文展示标签
	MatchedModelID string                      `json:"matchedModelId,omitempty"`
	ProviderName   string                      `json:"providerName,omitempty"`
	Currency       string                      `json:"currency,omitempty"`
	BillingMode    string                      `json:"billingMode,omitempty"`
	Note           string                      `json:"note,omitempty"`
	Tiers          []ReferencePriceTier        `json:"tiers"`
	Candidates     []ReferencePricingCandidate `json:"candidates,omitempty"`
}
