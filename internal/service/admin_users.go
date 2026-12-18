package service

import (
	"errors"
	"mfncanvas/internal/service/audit"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type AdminUserListItem struct {
	model.User
	CreditAccount model.CreditAccountPublic `json:"creditAccount"`
}

// AdminUserList 管理端用户分页结果。
type AdminUserList struct {
	Items []AdminUserListItem `json:"items"`
	Total int64               `json:"total"`
}

func ListAdminUsers(actor model.AuthUser, query model.Query, role, group string) (AdminUserList, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminUserList{}, err
	}
	users, total, err := repository.ListUsersFiltered(query, role, group)
	if err != nil {
		return AdminUserList{}, err
	}
	items := make([]AdminUserListItem, 0, len(users))
	for _, user := range users {
		user.Password = ""
		account, _ := repository.GetOrCreateCreditAccount(user.ID)
		items = append(items, AdminUserListItem{User: user, CreditAccount: repository.CreditAccountPublic(account)})
	}
	return AdminUserList{Items: items, Total: total}, nil
}

// AdminUserDetailCounts 用户详情关联计数。
type AdminUserDetailCounts struct {
	Ledger   int64 `json:"ledger"`
	Tasks    int64 `json:"tasks"`
	APICalls int64 `json:"apiCalls"`
	Audit    int64 `json:"audit"`
	Recharge int64 `json:"recharge"`
}

// AdminUserDetailView 管理端用户详情视图。
type AdminUserDetailView struct {
	User           model.User                `json:"user"`
	CreditAccount  model.CreditAccountPublic `json:"creditAccount"`
	UserGroup      model.PublicUserGroup     `json:"userGroup"`
	Storage        *AccountFileStorageUsage  `json:"storage"`
	StorageMetrics UserStorageMetrics        `json:"storageMetrics"`
	Counts         AdminUserDetailCounts     `json:"counts"`
}

func AdminUserDetail(actor model.AuthUser, userID string) (AdminUserDetailView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminUserDetailView{}, err
	}
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return AdminUserDetailView{}, err
	}
	if !ok {
		return AdminUserDetailView{}, errors.New("用户不存在")
	}
	user.Password = ""
	account, _ := repository.GetOrCreateCreditAccount(user.ID)
	now := timeNowUTC()
	usage, _ := ComputeAccountFileStorageUsage(user.ID, now, false)
	metrics, _ := BuildUserStorageMetrics(user.ID, usage, now)
	ledgerTotal, _ := repository.CountCreditLedgerByUser(user.ID)
	taskCount, _ := repository.CountUserTasks(user.ID)
	aiCount, _ := repository.CountAPICallLogsByUser(user.ID)
	auditCount, _ := repository.CountAdminAuditByTarget("user", user.ID)
	orderCount, _ := repository.CountPaymentOrdersByUser(user.ID)
	return AdminUserDetailView{
		User:           user,
		CreditAccount:  repository.CreditAccountPublic(account),
		UserGroup:      PublicUserGroupFor(user),
		Storage:        usage,
		StorageMetrics: metrics,
		Counts: AdminUserDetailCounts{
			Ledger: ledgerTotal, Tasks: taskCount, APICalls: aiCount,
			Audit: auditCount, Recharge: orderCount,
		},
	}, nil
}

// AdminBulkDisableResult 批量禁用结果。
type AdminBulkDisableResult struct {
	Disabled int `json:"disabled"`
}

func AdminBulkDisableUsers(actor model.AuthUser, ids []string) (AdminBulkDisableResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminBulkDisableResult{}, err
	}
	if len(ids) == 0 || len(ids) > 100 {
		return AdminBulkDisableResult{}, errors.New("批量禁用数量须在 1-100")
	}
	disabled := 0
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || id == actor.ID {
			continue
		}
		user, ok, err := repository.GetUserByID(id)
		if err != nil || !ok {
			continue
		}
		if user.Role == model.UserRoleAdmin {
			admins, _ := repository.CountActiveAdmins()
			if admins <= 1 {
				continue
			}
		}
		user.Status = model.UserStatusBan
		user.UpdatedAt = now()
		if _, err := repository.SaveUser(user); err != nil {
			continue
		}
		_ = repository.RevokeUserSessions(user.ID, "", now())
		_ = audit.AppendAdminAudit(actor.ID, "user.ban", "user", user.ID, "批量禁用用户", nil)
		disabled++
	}
	return AdminBulkDisableResult{Disabled: disabled}, nil
}

// AdminUserLedgerList 用户积分流水分页结果。
type AdminUserLedgerList struct {
	Items []model.CreditLedgerEntry `json:"items"`
	Total int64                     `json:"total"`
}

func AdminUserLedger(actor model.AuthUser, userID string, query model.Query) (AdminUserLedgerList, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminUserLedgerList{}, err
	}
	query.UserID = userID
	query.AccountID = model.PersonalAccountID(userID)
	items, total, err := repository.ListUserWalletLedgerEntries(query)
	if err != nil {
		return AdminUserLedgerList{}, err
	}
	return AdminUserLedgerList{Items: items, Total: total}, nil
}

// AdminUserTasksView 用户任务概览。
type AdminUserTasksView struct {
	ImageTasks []model.Task `json:"imageTasks"`
	VideoTasks []model.Task `json:"videoTasks"`
}

func AdminUserTasks(actor model.AuthUser, userID string) (AdminUserTasksView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminUserTasksView{}, err
	}
	images, _ := repository.ListUserTasksByTypes(userID, []string{"canvas_image"}, 50)
	videos, _ := repository.ListUserTasksByTypes(userID, []string{"video", "canvas_video"}, 50)
	return AdminUserTasksView{ImageTasks: images, VideoTasks: videos}, nil
}

func AdminUserAuditEvents(actor model.AuthUser, userID string, query model.Query) (audit.AdminAuditEventList, error) {
	if err := requireAdminAuth(actor); err != nil {
		return audit.AdminAuditEventList{}, err
	}
	items, total, err := repository.ListAdminAuditEventsByTarget("user", userID, query)
	if err != nil {
		return audit.AdminAuditEventList{}, err
	}
	return audit.AdminAuditEventList{Items: items, Total: total}, nil
}
