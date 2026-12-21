package service

import (
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

// AdminUserRecord 是管理端用户详情展示的用户字段投影（JSON 与 users 模型一致）。
type AdminUserRecord struct {
	ID                string `json:"id"`
	Username          string `json:"username"`
	Password          string `json:"password,omitempty"`
	Phone             string `json:"phone"`
	AvatarURL         string `json:"avatarUrl"`
	Role              string `json:"role"`
	UserGroup         string `json:"userGroup"`
	MembershipUntil   string `json:"membershipUntil"`
	WechatID          string `json:"wechatId"`
	Status            string `json:"status"`
	LastLoginAt       string `json:"lastLoginAt"`
	PasswordUpdatedAt string `json:"passwordUpdatedAt"`
	Extra             string `json:"extra"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

// AdminUserGroup 是用户公开组信息投影。
type AdminUserGroup struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	BadgeLabel       string `json:"badgeLabel"`
	BadgeStyle       string `json:"badgeStyle"`
	RatioBasisPoints int64  `json:"ratioBasisPoints"`
	MembershipEndsAt string `json:"membershipEndsAt,omitempty"`
}

// AdminUserCreditAccount 是算力账户公开投影。
type AdminUserCreditAccount struct {
	AvailableMicrocredits      int64 `json:"availableMicrocredits"`
	ReservedMicrocredits       int64 `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64 `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64 `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64 `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64 `json:"videoReservedMicrocredits"`
}

// AdminUserStorageUsage 是账号文件存储用量投影。
type AdminUserStorageUsage struct {
	UsedBytes      int64      `json:"usedBytes"`
	BaseBytes      int64      `json:"baseBytes"`
	GrantedBytes   int64      `json:"grantedBytes"`
	TotalBytes     int64      `json:"totalBytes"`
	Unlimited      bool       `json:"unlimited"`
	OverLimit      bool       `json:"overLimit"`
	OverLimitSince *time.Time `json:"overLimitSince,omitempty"`
	ReadOnlyAt     *time.Time `json:"readOnlyAt,omitempty"`
	ReadOnly       bool       `json:"readOnly"`
	NextExpiresAt  *time.Time `json:"nextExpiresAt,omitempty"`
}

// AdminStorageMetricsFile 文件存储指标块。
type AdminStorageMetricsFile struct {
	Label          string `json:"label"`
	Used           int64  `json:"used"`
	Limit          int64  `json:"limit"`
	Unlimited      bool   `json:"unlimited"`
	Base           int64  `json:"base"`
	Granted        int64  `json:"granted"`
	OverLimit      bool   `json:"overLimit"`
	ReadOnly       bool   `json:"readOnly"`
	OverLimitSince string `json:"overLimitSince"`
	ReadOnlyAt     string `json:"readOnlyAt"`
	NextExpiresAt  string `json:"nextExpiresAt"`
}

type AdminStorageMetricsDaily struct {
	Label string `json:"label"`
	Used  int64  `json:"used"`
	Limit int64  `json:"limit"`
}

type AdminStorageMetricsStructured struct {
	Label       string `json:"label"`
	Used        int64  `json:"used"`
	Limit       int64  `json:"limit"`
	CanvasCount int64  `json:"canvasCount"`
	CanvasLimit int64  `json:"canvasLimit"`
	AssetCount  int64  `json:"assetCount"`
	AssetLimit  int64  `json:"assetLimit"`
}

type AdminStorageMetricsTask struct {
	Label      string `json:"label"`
	Bytes      int64  `json:"bytes"`
	BytesLimit int64  `json:"bytesLimit"`
	Count      int64  `json:"count"`
	CountLimit int64  `json:"countLimit"`
}

// AdminUserStorageMetrics 分层存储指标投影。
type AdminUserStorageMetrics struct {
	File       AdminStorageMetricsFile       `json:"file"`
	Daily      AdminStorageMetricsDaily      `json:"daily"`
	Structured AdminStorageMetricsStructured `json:"structured"`
	Task       AdminStorageMetricsTask       `json:"task"`
}

// AdminUserDetailView 用户详情聚合视图。
type AdminUserDetailView struct {
	User           AdminUserRecord         `json:"user"`
	CreditAccount  AdminUserCreditAccount  `json:"creditAccount"`
	UserGroup      AdminUserGroup          `json:"userGroup"`
	Storage        *AdminUserStorageUsage  `json:"storage"`
	StorageMetrics AdminUserStorageMetrics `json:"storageMetrics"`
	Counts         AdminUserDetailCounts   `json:"counts"`
	Errors         AdminUserDetailErrors   `json:"errors,omitempty"`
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

// AdminLedgerEntry 用户积分流水投影（JSON 字段与 billing 模型一致）。
type AdminLedgerEntry struct {
	ID                         string  `json:"id"`
	AccountID                  string  `json:"accountId"`
	UserID                     string  `json:"userId"`
	TeamID                     string  `json:"teamId,omitempty"`
	MembershipID               string  `json:"membershipId,omitempty"`
	TransferID                 string  `json:"transferId,omitempty"`
	Type                       string  `json:"type"`
	AmountMicrocredits         int64   `json:"amountMicrocredits"`
	AvailableDeltaMicrocredits int64   `json:"availableDeltaMicrocredits"`
	ReservedDeltaMicrocredits  int64   `json:"reservedDeltaMicrocredits"`
	AvailableAfterMicrocredits int64   `json:"availableAfterMicrocredits"`
	ReservedAfterMicrocredits  int64   `json:"reservedAfterMicrocredits"`
	BillingOrderID             string  `json:"billingOrderId,omitempty"`
	PaymentOrderID             string  `json:"paymentOrderId,omitempty"`
	RedeemCodeID               string  `json:"redeemCodeId,omitempty"`
	ActorUserID                string  `json:"actorUserId,omitempty"`
	Model                      string  `json:"model,omitempty"`
	ChannelID                  string  `json:"channelId,omitempty"`
	Scene                      string  `json:"scene,omitempty"`
	Pool                       string  `json:"pool,omitempty"`
	ReferenceKey               *string `json:"referenceKey,omitempty"`
	Note                       string  `json:"note,omitempty"`
	CreatedAt                  string  `json:"createdAt"`
	Amount                     float64 `json:"amount"`
	Balance                    float64 `json:"balance"`
	BalanceMicrocredits        int64   `json:"balanceMicrocredits"`
	UserDisplayName            string  `json:"userDisplayName,omitempty"`
	BillingStatus              string  `json:"billingStatus,omitempty"`
	ReservedMicrocredits       int64   `json:"reservedMicrocredits,omitempty"`
	ChargedMicrocredits        int64   `json:"chargedMicrocredits,omitempty"`
	RefundedMicrocredits       int64   `json:"refundedMicrocredits,omitempty"`
}

type AdminUserLedgerList struct {
	Items []AdminLedgerEntry `json:"items"`
	Total int64              `json:"total"`
}

// AdminUserTasksView 用户任务概览。
type AdminUserTasksView struct {
	ImageTasks []generationdto.Task `json:"imageTasks"`
	VideoTasks []generationdto.Task `json:"videoTasks"`
}
