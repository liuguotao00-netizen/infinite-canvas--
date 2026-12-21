package dto

import (
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

type Actor = userprincipal.Actor
type Name struct{ ID, Username string }

// AdminCreditAccount 是管理端用户列表/详情使用的算力账户公开投影（显式 typed 字段）。
type AdminCreditAccount struct {
	AvailableMicrocredits      int64 `json:"availableMicrocredits"`
	ReservedMicrocredits       int64 `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64 `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64 `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64 `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64 `json:"videoReservedMicrocredits"`
}

// AdminUserListItem 是管理端用户列表项：用户字段与算力账户投影均为显式类型。
type AdminUserListItem struct {
	User          User               `json:"user"`
	CreditAccount AdminCreditAccount `json:"creditAccount"`
}

// AdminUserList 管理端用户分页结果。
type AdminUserList struct {
	Items []AdminUserListItem `json:"items"`
	Total int64               `json:"total"`
}

// AdminBulkDisableResult 批量禁用结果。
type AdminBulkDisableResult struct {
	Disabled int `json:"disabled"`
}
