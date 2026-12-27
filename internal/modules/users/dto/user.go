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

// User 系统用户 DTO。
type User struct {
	ID                string     `json:"id"`
	Username          string     `json:"username"`
	DisplayName       string     `json:"displayName,omitempty"`
	Password          string     `json:"password,omitempty"`
	Phone             string     `json:"phone"`
	AvatarURL         string     `json:"avatarUrl"`
	Role              UserRole   `json:"role"`
	UserGroup         string     `json:"userGroup"`       // 基础组 code；空=default
	MembershipUntil   string     `json:"membershipUntil"` // 会员权益链游标
	WechatID          string     `json:"wechatId"`
	Status            UserStatus `json:"status"`
	LastLoginAt       string     `json:"lastLoginAt"`
	PasswordUpdatedAt string     `json:"passwordUpdatedAt"`
	Extra             string     `json:"extra"`
	CreatedAt         string     `json:"createdAt"`
	UpdatedAt         string     `json:"updatedAt"`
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
