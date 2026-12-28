package dto

// PromptSyncCustomSource 管理员配置的自定义外部 JSON 提示词源。
type PromptSyncCustomSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// PromptSyncConfig 外部提示词库同步配置。
type PromptSyncConfig struct {
	AutoSyncEnabled   bool                     `json:"autoSyncEnabled"`
	IntervalHours     int                      `json:"intervalHours"`
	GithubProxyPrefix string                   `json:"githubProxyPrefix"`
	YouMindEnabled    bool                     `json:"youMindEnabled"`
	SeedanceEnabled   bool                     `json:"seedanceEnabled"`
	CustomSources     []PromptSyncCustomSource `json:"customSources"`
}

// PromptSyncSourceResult 单个外部提示词源的同步结果。
type PromptSyncSourceResult struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"` // builtin | custom
	UpstreamCount int    `json:"upstreamCount"`
	Created       int    `json:"created"`
	Updated       int    `json:"updated"`
	Error         string `json:"error,omitempty"`
}

// PromptSyncState 最近一次外部提示词同步记录。
type PromptSyncState struct {
	LastAttemptAt string                   `json:"lastAttemptAt,omitempty"`
	LastSuccessAt string                   `json:"lastSuccessAt,omitempty"`
	Trigger       string                   `json:"trigger,omitempty"` // manual | schedule
	LastError     string                   `json:"lastError,omitempty"`
	Sources       []PromptSyncSourceResult `json:"sources"`
}

// PromptSyncStatus 管理端查看外部提示词同步状态与配置的聚合视图。
type PromptSyncStatus struct {
	Config     PromptSyncConfig `json:"config"`
	State      PromptSyncState  `json:"state"`
	Running    bool             `json:"running"`
	NextSyncAt string           `json:"nextSyncAt,omitempty"`
}
