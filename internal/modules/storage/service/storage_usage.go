package service

// UserStorageUsageFile 文件存储占用（账号级）。
type UserStorageUsageFile struct {
	Used           int64  `json:"used"`
	Base           int64  `json:"base"`
	Granted        int64  `json:"granted"`
	Total          int64  `json:"total"`
	Unlimited      bool   `json:"unlimited"`
	OverLimit      bool   `json:"overLimit"`
	ReadOnly       bool   `json:"readOnly"`
	OverLimitSince string `json:"overLimitSince,omitempty"`
	ReadOnlyAt     string `json:"readOnlyAt,omitempty"`
}

// UserStorageUsageDaily 当日上传占用。
type UserStorageUsageDaily struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
}

// UserStorageUsageStructured 结构化数据占用（画布 + 素材）。
type UserStorageUsageStructured struct {
	Used        int64 `json:"used"`
	Limit       int64 `json:"limit"`
	CanvasCount int64 `json:"canvasCount"`
	CanvasLimit int64 `json:"canvasLimit"`
	AssetCount  int64 `json:"assetCount"`
	AssetLimit  int64 `json:"assetLimit"`
}

// UserStorageUsageTask 任务数据占用。
type UserStorageUsageTask struct {
	Bytes      int64 `json:"bytes"`
	BytesLimit int64 `json:"bytesLimit"`
	Count      int64 `json:"count"`
	CountLimit int64 `json:"countLimit"`
}

// UserStorageUsageMembership 会员/用户组状态。
type UserStorageUsageMembership struct {
	Active         bool   `json:"active"`
	BaseGroup      string `json:"baseGroup"`
	EffectiveGroup string `json:"effectiveGroup"`
	EndsAt         string `json:"endsAt"`
	BadgeLabel     string `json:"badgeLabel"`
	BadgeStyle     string `json:"badgeStyle"`
}
