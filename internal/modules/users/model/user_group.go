package model

// UserGroup 用户组（折扣/点价/渠道/角标）。
type UserGroup struct {
	ID                       string `json:"id" gorm:"primaryKey"`
	Code                     string `json:"code" gorm:"uniqueIndex;size:40"`
	Name                     string `json:"name" gorm:"size:80"`
	Description              string `json:"description" gorm:"size:500"`
	BadgeLabel               string `json:"badgeLabel" gorm:"size:16"`
	BadgeStyle               string `json:"badgeStyle" gorm:"size:16"` // none | vip | svip
	SortOrder                int    `json:"sortOrder"`
	RatioBasisPoints         int64  `json:"ratioBasisPoints"` // 10000 = 1.0
	PointsPerUSDMicrocredits int64  `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64  `json:"pointsPerCnyMicrocredits"`
	AllChannels              bool   `json:"allChannels"`
	MaxCharacterCards        int    `json:"maxCharacterCards" gorm:"type:integer;not null;default:0"` // 0 表示不限
	MaxProductCards          int    `json:"maxProductCards" gorm:"type:integer;not null;default:0"`   // 0 表示不限
	ModelOverridesJSON       string `json:"-" gorm:"type:text"`
	CreatedAt                string `json:"createdAt" gorm:"size:64"`
	UpdatedAt                string `json:"updatedAt" gorm:"size:64"`
}

// UserGroupChannel 用户组可见渠道（channel_id = ModelChannel.ID）。
type UserGroupChannel struct {
	GroupID   string `json:"groupId" gorm:"primaryKey;size:64"`
	ChannelID string `json:"channelId" gorm:"primaryKey;size:64"`
}
