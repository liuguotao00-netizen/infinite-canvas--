package model

import usersdto "mfncanvas/internal/modules/users/dto"

// User 系统用户持久化模型（算力余额由 billing 账户动态投影，不含历史废弃列）。
type User struct {
	ID                string              `json:"id" gorm:"primaryKey"`
	Username          string              `json:"username" gorm:"size:64;uniqueIndex"`
	DisplayName       string              `json:"displayName,omitempty" gorm:"size:64;not null;default:''"`
	Password          string              `json:"password,omitempty" gorm:"size:60"`
	Phone             string              `json:"phone" gorm:"size:32;uniqueIndex:idx_users_phone_unique,where:phone <> ''"`
	AvatarURL         string              `json:"avatarUrl"`
	Role              usersdto.UserRole   `json:"role" gorm:"size:32"`
	UserGroup         string              `json:"userGroup" gorm:"size:40;index"` // 基础组 code；空=default
	MembershipUntil   string              `json:"membershipUntil" gorm:"size:64"` // 会员权益链游标
	WechatID          string              `json:"wechatId" gorm:"size:191"`
	Status            usersdto.UserStatus `json:"status" gorm:"size:32"`
	LastLoginAt       string              `json:"lastLoginAt" gorm:"size:64"`
	PasswordUpdatedAt string              `json:"passwordUpdatedAt" gorm:"size:64"`
	Extra             string              `json:"extra" gorm:"type:text"`
	CreatedAt         string              `json:"createdAt" gorm:"size:64"`
	UpdatedAt         string              `json:"updatedAt" gorm:"size:64"`
}
