package dto

import (
	pricevalue "mfncanvas/internal/shared/pricing"
)

// ChannelPriceTier 是渠道价档投影到 billing 的窄 DTO；与 channels 共用 shared/pricing 纯类型。
type ChannelPriceTier = pricevalue.ChannelPriceTier

// ChannelPricing 是一次报价所需的渠道模型定价快照；与 channels 共用 shared/pricing 纯类型。
type ChannelPricing = pricevalue.ChannelPricing

// UserGroupPricing 是 users 用户组定价参数的窄投影。
type UserGroupPricing struct {
	Code                     string
	RatioBasisPoints         int64
	PointsPerUSDMicrocredits int64
	PointsPerCNYMicrocredits int64
	ModelOverridesJSON       string
}

// TokenUsage 是上游响应解析出的 Token 用量（由 logs 模块公开解析器提供）。
type TokenUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
}

// MembershipSalesSetting 会员销售总开关。
type MembershipSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}

// StorageSalesSetting 存储扩容销售总开关。
type StorageSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}

// PaymentSalesFlags 仅是销售开关聚合读取结果。
type PaymentSalesFlags struct {
	MembershipEnabled bool
	StorageEnabled    bool
}

// UserIdentity 是 users 模块公开的用户最小投影。
type UserIdentity struct {
	ID              string
	UserGroup       string
	MembershipUntil string
}

// MembershipStatusView 用户端会员状态视图，字段与原 JSON 契约一致。
type MembershipStatusView struct {
	SalesEnabled        bool                 `json:"salesEnabled"`
	StorageSalesEnabled bool                 `json:"storageSalesEnabled"`
	BaseGroup           string               `json:"baseGroup"`
	EffectiveGroup      string               `json:"effectiveGroup"`
	EndsAt              string               `json:"endsAt"`
	Periods             []MembershipPeriod   `json:"periods"`
	Cards               []MembershipCardView `json:"cards"`
	AllCards            []MembershipCardView `json:"allCards"`
}

// MembershipCardView 固定四卡投影；JSON 字段与 model.MembershipCard 一致。
type MembershipCardView struct {
	Term                string `json:"term"`
	Enabled             bool   `json:"enabled"`
	Currency            string `json:"currency"`
	AmountFen           int    `json:"amountFen"`
	MembershipGroup     string `json:"membershipGroup"`
	CreditsMicrocredits int64  `json:"creditsMicrocredits"`
	DurationDays        int    `json:"durationDays"`
	Name                string `json:"name"`
}
