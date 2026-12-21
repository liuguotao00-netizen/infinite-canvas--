package dto

// GroupModelOverride 是用户组按模型键覆盖的倍率/汇率投影。
type GroupModelOverride struct {
	RatioBasisPoints         int64
	PointsPerUSDMicrocredits int64
	PointsPerCNYMicrocredits int64
}

// GroupAccess 是渠道目录/逻辑模型路由使用的用户分组权限投影。
type GroupAccess struct {
	UserID          string
	IsAdmin         bool
	GroupCode       string
	AllChannels     bool
	AllowedChannels map[string]bool
	MultiplierBPS   int64
	ModelOverrides  map[string]GroupModelOverride
}

// UserGroupPricing 是分组计价参数投影。
type UserGroupPricing struct {
	Code                     string
	RatioBasisPoints         int64
	PointsPerUSDMicrocredits int64
	PointsPerCNYMicrocredits int64
	ModelOverridesJSON       string
}
