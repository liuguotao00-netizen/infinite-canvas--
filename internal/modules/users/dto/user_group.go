package dto

import userprincipal "mfncanvas/internal/shared/userprincipal"

const DefaultUserGroupCode = "default"

// UserGroup 用户组（折扣/点价/渠道/角标）。
type UserGroup struct {
	ID                       string `json:"id"`
	Code                     string `json:"code"`
	Name                     string `json:"name"`
	Description              string `json:"description"`
	BadgeLabel               string `json:"badgeLabel"`
	BadgeStyle               string `json:"badgeStyle"` // none | vip | svip
	SortOrder                int    `json:"sortOrder"`
	RatioBasisPoints         int64  `json:"ratioBasisPoints"` // 10000 = 1.0
	PointsPerUSDMicrocredits int64  `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64  `json:"pointsPerCnyMicrocredits"`
	AllChannels              bool   `json:"allChannels"`
	MaxCharacterCards        int    `json:"maxCharacterCards"` // 0 表示不限
	MaxProductCards          int    `json:"maxProductCards"`   // 0 表示不限
	ModelOverridesJSON       string `json:"-"`
	CreatedAt                string `json:"createdAt"`
	UpdatedAt                string `json:"updatedAt"`
}

// UserGroupModelOverride 组内模型定价覆盖。
type UserGroupModelOverride struct {
	ModelKey                 string `json:"modelKey"`
	RatioBasisPoints         int64  `json:"ratioBasisPoints"`
	PointsPerUSDMicrocredits int64  `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64  `json:"pointsPerCnyMicrocredits"`
}

// PublicUserGroup 会话公开组信息（共享唯一 DTO）。
type PublicUserGroup = userprincipal.PublicUserGroup
