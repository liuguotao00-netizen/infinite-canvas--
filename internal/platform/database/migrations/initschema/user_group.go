package initschema

const DefaultUserGroupCode = "default"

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
	ModelOverridesJSON       string `json:"-" gorm:"type:text"`
	CreatedAt                string `json:"createdAt" gorm:"size:64"`
	UpdatedAt                string `json:"updatedAt" gorm:"size:64"`
}

// UserGroupChannel 用户组可见渠道（channel_id = ModelChannel.ID）。
type UserGroupChannel struct {
	GroupID   string `json:"groupId" gorm:"primaryKey;size:64"`
	ChannelID string `json:"channelId" gorm:"primaryKey;size:64"`
}

// UserGroupModelOverride 组内模型定价覆盖。
type UserGroupModelOverride struct {
	ModelKey                 string `json:"modelKey"`
	RatioBasisPoints         int64  `json:"ratioBasisPoints"`
	PointsPerUSDMicrocredits int64  `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64  `json:"pointsPerCnyMicrocredits"`
}

// PublicUserGroup 会话公开组信息。
type PublicUserGroup struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	BadgeLabel       string `json:"badgeLabel"`
	BadgeStyle       string `json:"badgeStyle"`
	RatioBasisPoints int64  `json:"ratioBasisPoints"`
	MembershipEndsAt string `json:"membershipEndsAt,omitempty"`
}
