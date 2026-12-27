package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/shared/userprincipal"
)

// AdminUserView 是管理端用户的 typed HTTP 响应视图（扁平用户字段 + typed credits/creditAccount，无密码字段）。
type AdminUserView struct {
	ID                string                          `json:"id"`
	Username          string                          `json:"username"`
	DisplayName       string                          `json:"displayName"`
	Phone             string                          `json:"phone"`
	AvatarURL         string                          `json:"avatarUrl"`
	Role              string                          `json:"role"`
	UserGroup         string                          `json:"userGroup"`
	MembershipUntil   string                          `json:"membershipUntil"`
	WechatID          string                          `json:"wechatId"`
	Status            string                          `json:"status"`
	LastLoginAt       string                          `json:"lastLoginAt"`
	PasswordUpdatedAt string                          `json:"passwordUpdatedAt"`
	Extra             string                          `json:"extra"`
	CreatedAt         string                          `json:"createdAt"`
	UpdatedAt         string                          `json:"updatedAt"`
	Credits           float64                         `json:"credits"`
	CreditAccount     *billingdto.CreditAccountPublic `json:"creditAccount,omitempty"`
}

// AdminUserDetailView 用户详情聚合视图，直接复用各领域 canonical DTO 避免镜像搬运。
type AdminUserDetailView struct {
	User           AdminUserView                       `json:"user"`
	CreditAccount  billingdto.CreditAccountPublic      `json:"creditAccount"`
	UserGroup      userprincipal.PublicUserGroup       `json:"userGroup"`
	Storage        *storageMod.AccountFileStorageUsage `json:"storage"`
	StorageMetrics storagesvc.UserStorageMetrics       `json:"storageMetrics"`
	Counts         AdminUserDetailCounts               `json:"counts"`
	Errors         AdminUserDetailErrors               `json:"errors,omitempty"`
}

// AdminUserDetailErrors 记录用户详情外围分区的查询错误，避免把查询失败伪装成 0/空。
type AdminUserDetailErrors struct {
	Storage  string `json:"storage,omitempty"`
	Ledger   string `json:"ledger,omitempty"`
	Tasks    string `json:"tasks,omitempty"`
	APICalls string `json:"apiCalls,omitempty"`
	Audit    string `json:"audit,omitempty"`
	Recharge string `json:"recharge,omitempty"`
}

// AdminUserLedgerList 用户积分流水列表视图。
type AdminUserLedgerList struct {
	Items []billingdto.CreditLedgerEntry `json:"items"`
	Total int64                          `json:"total"`
}

// AdminUserTasksView 用户任务概览。
type AdminUserTasksView struct {
	ImageTasks []generationdto.Task `json:"imageTasks"`
	VideoTasks []generationdto.Task `json:"videoTasks"`
}
