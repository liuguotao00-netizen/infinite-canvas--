package model

import "strings"

type UserRole string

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
	Credits           float64    `json:"credits" gorm:"type:decimal(20,2)"`
	WechatID          string     `json:"wechatId" gorm:"size:191"`
	QwenSub           string     `json:"qwenSub" gorm:"size:191;index"`
	QwenOrgID         string     `json:"qwenOrgId" gorm:"size:191"`
	QwenAccessToken   string     `json:"-" gorm:"type:text"`
	QwenRefreshToken  string     `json:"-" gorm:"type:text"`
	QwenTokenExpires  string     `json:"-" gorm:"size:64"`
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

// AuthUser 用户公开信息。
type AuthUser struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	PhoneMasked string   `json:"phoneMasked"`
	AvatarURL   string   `json:"avatarUrl"`
	Role        UserRole `json:"role"`
	Credits     float64  `json:"credits"`
	HasPassword bool     `json:"hasPassword"`
	QwenLinked  bool     `json:"qwenLinked"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

// AuthSession 登录会话信息。
type AuthSession struct {
	Token        string   `json:"token"`
	RefreshToken string   `json:"refreshToken"`
	ExpiresIn    int64    `json:"expiresIn"`
	User         AuthUser `json:"user"`
}

func PublicUser(user User) AuthUser {
	return AuthUser{
		ID:          user.ID,
		Username:    user.Username,
		PhoneMasked: MaskPhone(user.Phone),
		AvatarURL:   user.AvatarURL,
		Role:        user.Role,
		Credits:     user.Credits,
		HasPassword: user.Password != "",
		QwenLinked:  strings.TrimSpace(user.QwenSub) != "",
		CreatedAt:   user.CreatedAt,
		UpdatedAt:   user.UpdatedAt,
	}
}

type CreditLogType string

const (
	CreditLogTypeAdminAdjust      CreditLogType = "admin_adjust"
	CreditLogTypeAIConsume        CreditLogType = "ai_consume"
	CreditLogTypeAIRefund         CreditLogType = "ai_refund"
	CreditLogTypeRechargePackage  CreditLogType = "recharge_package"
	CreditLogTypeRechargeBonus    CreditLogType = "recharge_bonus"
	CreditLogTypeCreditExpire     CreditLogType = "credit_expire"
)

// CreditLog 用户算力点变更流水。
type CreditLog struct {
	ID        string        `json:"id" gorm:"primaryKey"`
	UserID    string        `json:"userId" gorm:"index"`
	Type      CreditLogType `json:"type" gorm:"size:32"`
	Amount    float64       `json:"amount" gorm:"type:decimal(20,2)"`
	Balance   float64       `json:"balance" gorm:"type:decimal(20,2)"`
	RelatedID string        `json:"relatedId" gorm:"size:191"`
	Remark    string        `json:"remark"`
	Extra     string        `json:"extra" gorm:"type:text"`
	CreatedAt string        `json:"createdAt" gorm:"size:64;index"`

	UserDisplayName string `json:"userDisplayName" gorm:"->;-:migration"`
}

type CreditLogList struct {
	Items []CreditLog `json:"items"`
	Total int         `json:"total"`
}

// MaskPhone 输出 138****8000 形式的脱敏手机号。
func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return phone
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}
