// Package userprincipal 是 HTTP 会话与上下文共享的唯一登录用户 DTO，避免各模块重复定义并逐字段复制。
package userprincipal

type UserRole string

type PublicUserGroup struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	BadgeLabel       string `json:"badgeLabel"`
	BadgeStyle       string `json:"badgeStyle"`
	RatioBasisPoints int64  `json:"ratioBasisPoints"`
	MembershipEndsAt string `json:"membershipEndsAt,omitempty"`
}

type AuthUser struct {
	ID          string          `json:"id"`
	Username    string          `json:"username"`
	DisplayName string          `json:"displayName,omitempty"`
	PhoneMasked string          `json:"phoneMasked"`
	AvatarURL   string          `json:"avatarUrl"`
	Role        UserRole        `json:"role"`
	Credits     float64         `json:"credits"`
	HasPassword bool            `json:"hasPassword"`
	UserGroup   PublicUserGroup `json:"userGroup"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
}

// Actor 是跨模块用例需要的操作者窄投影。
type Actor struct {
	ID        string
	Username  string
	Role      string
	UserGroup string
}

// Actor 把会话公开用户投影为用例 Actor，保证各模块构造口径一致。
func (u AuthUser) Actor() Actor {
	return Actor{ID: u.ID, Username: u.Username, Role: string(u.Role), UserGroup: u.UserGroup.Code}
}

func (a Actor) IsAdmin() bool { return a.Role == "admin" }
