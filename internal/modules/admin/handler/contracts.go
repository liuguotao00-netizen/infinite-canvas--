package admin

import (
	sql "database/sql"

	json "encoding/json"

	adminsvc "mfncanvas/internal/modules/admin/service"

	storage "mfncanvas/internal/modules/storage"

	storagesvc "mfncanvas/internal/modules/storage/service"

	time "time"
)

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。
type PromptCategory struct {
	Category  string `json:"category"`
	Name      string `json:"name"`
	ParentID  string `json:"parentId"`
	Level     int    `json:"level"`
	SortOrder int    `json:"sortOrder"`
	UpdatedAt string `json:"updatedAt"`
}

type PromptList struct {
	Items      []Prompt         `json:"items"`
	Tags       []string         `json:"tags"`
	Categories []PromptCategory `json:"categories"`
	Total      int              `json:"total"`
}

type Prompt struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	CoverURL  string   `json:"coverUrl"`
	Prompt    string   `json:"prompt"`
	Tags      []string `json:"tags"`
	Category  string   `json:"category"`
	GithubURL string   `json:"githubUrl"`
	Preview   string   `json:"preview"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type ModelCapabilityTemplate struct {
	ID                   string          `json:"id"`
	Name                 string          `json:"name"`
	Capability           string          `json:"capability"`
	CapabilityConfigJSON string          `json:"-"`
	CapabilityConfig     json.RawMessage `json:"capabilityConfig"`
	CreatedBy            string          `json:"createdBy"`
	CreatedAt            time.Time       `json:"createdAt"`
	UpdatedAt            time.Time       `json:"updatedAt"`
	DeletedAt            sql.NullTime    `json:"-"`
}

type AdminChannelModelTestResult struct {
	DurationMs int64 `json:"durationMs"`
}

type CreditPolicy struct {
	DefaultMultiplierBPS     int64            `json:"defaultMultiplierBasisPoints"`
	ModelMultiplierBPS       map[string]int64 `json:"modelMultiplierBasisPoints"`
	SignupBonusMicrocredits  int64            `json:"signupBonusMicrocredits,omitempty"`
	CheckinBonusMicrocredits int64            `json:"checkinBonusMicrocredits,omitempty"`
}

// AdminUserView 是管理端用户的 typed HTTP 响应视图（扁平用户字段 + typed credits/creditAccount）。
type AdminUserView struct {
	ID                string               `json:"id"`
	Username          string               `json:"username"`
	Phone             string               `json:"phone"`
	AvatarURL         string               `json:"avatarUrl"`
	Role              string               `json:"role"`
	UserGroup         string               `json:"userGroup"`
	MembershipUntil   string               `json:"membershipUntil"`
	WechatID          string               `json:"wechatId"`
	Status            string               `json:"status"`
	LastLoginAt       string               `json:"lastLoginAt"`
	PasswordUpdatedAt string               `json:"passwordUpdatedAt"`
	Extra             string               `json:"extra"`
	CreatedAt         string               `json:"createdAt"`
	UpdatedAt         string               `json:"updatedAt"`
	Credits           float64              `json:"credits"`
	CreditAccount     *CreditAccountPublic `json:"creditAccount,omitempty"`
}

// AdminUserListResponse 管理端用户分页响应。
type AdminUserListResponse struct {
	Items []AdminUserView `json:"items"`
	Total int64           `json:"total"`
}

// AdminUserSaveRequest 是管理端保存用户的严格请求 DTO：只允许 id/username/phone/role/status/userGroup/password。
type AdminUserSaveRequest struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Phone     string `json:"phone"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	UserGroup string `json:"userGroup"`
	Password  string `json:"password"`
}

type AdminUserDetailView struct {
	User           AdminUserView                    `json:"user"`
	CreditAccount  CreditAccountPublic              `json:"creditAccount"`
	UserGroup      PublicUserGroup                  `json:"userGroup"`
	Storage        *storage.AccountFileStorageUsage `json:"storage"`
	StorageMetrics storagesvc.UserStorageMetrics    `json:"storageMetrics"`
	Counts         adminsvc.AdminUserDetailCounts   `json:"counts"`
	Errors         adminsvc.AdminUserDetailErrors   `json:"errors,omitempty"`
}
