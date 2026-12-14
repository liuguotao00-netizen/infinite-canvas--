package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type AdminUserListItem struct {
	model.User
	CreditAccount map[string]any `json:"creditAccount"`
}

func ListAdminUsers(actor model.AuthUser, query model.Query, role, group string) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	users, total, err := repository.ListUsersFiltered(query, role, group)
	if err != nil {
		return nil, err
	}
	items := make([]AdminUserListItem, 0, len(users))
	for _, user := range users {
		user.Password = ""
		account, _ := repository.GetOrCreateCreditAccount(user.ID)
		items = append(items, AdminUserListItem{User: user, CreditAccount: repository.CreditAccountPublic(account)})
	}
	return map[string]any{"items": items, "total": total}, nil
}

func AdminUserDetail(actor model.AuthUser, userID string) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("用户不存在")
	}
	user.Password = ""
	account, _ := repository.GetOrCreateCreditAccount(user.ID)
	now := timeNowUTC()
	usage, _ := ComputeAccountFileStorageUsage(user.ID, now, false)
	metrics, _ := BuildUserStorageMetrics(user.ID, usage, now)
	ledgerTotal, _ := repository.CountCreditLedgerByUser(user.ID)
	taskCount, _ := repository.CountUserTasks(user.ID)
	aiCount, _ := repository.CountAICallLogsByUser(user.ID)
	auditCount, _ := repository.CountAdminAuditByTarget("user", user.ID)
	orderCount, _ := repository.CountPaymentOrdersByUser(user.ID)
	return map[string]any{
		"user":          user,
		"creditAccount": repository.CreditAccountPublic(account),
		"userGroup":     PublicUserGroupFor(user),
		"storage":       usage,
		"storageMetrics": metrics,
		"counts": map[string]any{
			"ledger": ledgerTotal, "tasks": taskCount, "apiCalls": aiCount,
			"audit": auditCount, "recharge": orderCount,
		},
	}, nil
}

func AdminBulkDisableUsers(actor model.AuthUser, ids []string) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > 100 {
		return nil, errors.New("批量禁用数量须在 1-100")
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
		_ = AppendAdminAudit(actor.ID, "user.ban", "user", user.ID, "批量禁用用户", nil)
		disabled++
	}
	return map[string]any{"disabled": disabled}, nil
}

func AdminUserLedger(actor model.AuthUser, userID string, query model.Query) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	query.UserID = userID
	query.AccountID = model.PersonalAccountID(userID)
	items, total, err := repository.ListUserWalletLedgerEntries(query)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "total": total}, nil
}

func AdminUserTasks(actor model.AuthUser, userID string) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	images, _ := repository.ListUserTasksByTypes(userID, []string{"canvas_image"}, 50)
	videos, _ := repository.ListUserTasksByTypes(userID, []string{"video", "canvas_video"}, 50)
	return map[string]any{"imageTasks": images, "videoTasks": videos}, nil
}

func AdminUserAuditEvents(actor model.AuthUser, userID string, query model.Query) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	items, total, err := repository.ListAdminAuditEventsByTarget("user", userID, query)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "total": total}, nil
}
