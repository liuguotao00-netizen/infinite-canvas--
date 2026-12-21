package dto

import userprincipal "mfncanvas/internal/shared/userprincipal"

type UserRole = userprincipal.UserRole

const (
	UserRoleGuest UserRole = "guest"
	UserRoleUser  UserRole = "user"
	UserRoleAdmin UserRole = "admin"
)

type UserStatus string

const (
	UserStatusActive UserStatus = "active"
	UserStatusBan    UserStatus = "ban"
)

// User 系统用户。
type User struct {
	ID                string     `json:"id" gorm:"primaryKey"`
	Username          string     `json:"username" gorm:"size:64;uniqueIndex"`
	Password          string     `json:"password,omitempty" gorm:"size:60"`
	Phone             string     `json:"phone" gorm:"size:32;index"`
	AvatarURL         string     `json:"avatarUrl"`
	Role              UserRole   `json:"role" gorm:"size:32"`
	UserGroup         string     `json:"userGroup" gorm:"size:40;index"` // 基础组 code；空=default
	MembershipUntil   string     `json:"membershipUntil" gorm:"size:64"` // 会员权益链游标
	WechatID          string     `json:"wechatId" gorm:"size:191"`
	Status            UserStatus `json:"status" gorm:"size:32"`
	LastLoginAt       string     `json:"lastLoginAt" gorm:"size:64"`
	PasswordUpdatedAt string     `json:"passwordUpdatedAt" gorm:"size:64"`
	Extra             string     `json:"extra" gorm:"type:text"`
	CreatedAt         string     `json:"createdAt" gorm:"size:64"`
	UpdatedAt         string     `json:"updatedAt" gorm:"size:64"`
}

// UserList 用户分页结果。
type UserList struct {
	Items []User `json:"items"`
	Total int    `json:"total"`
}

// AuthUser 用户公开信息（共享唯一 DTO）。
type AuthUser = userprincipal.AuthUser

// AuthSession 登录会话信息。
type AuthSession struct {
	Token        string   `json:"token"`
	RefreshToken string   `json:"refreshToken"`
	ExpiresIn    int64    `json:"expiresIn"`
	User         AuthUser `json:"user"`
}

// MaskPhone 输出 138****8000 形式的脱敏手机号。
func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return phone
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
