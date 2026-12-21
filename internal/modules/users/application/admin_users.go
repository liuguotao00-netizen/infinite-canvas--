package application

import (
	"context"
	"strings"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminListUsers 管理端用户分页列表；密码字段一律清空，算力账户由 billing 公开端口投影。
func (svc Service) AdminListUsers(actor usersdto.Actor, query kernel.Query, role, group string) (usersdto.AdminUserList, error) {
	if err := requireAdminActor(actor); err != nil {
		return usersdto.AdminUserList{}, err
	}
	store := svc.store
	users, total, err := usersrepository.NewStore(store).ListUsersFiltered(query, role, group)
	if err != nil {
		return usersdto.AdminUserList{}, err
	}
	items := make([]usersdto.AdminUserListItem, 0, len(users))
	for _, user := range users {
		user.Password = ""
		if svc.deps.AdminCreditAccount == nil {
			return usersdto.AdminUserList{}, kernel.NewAppError(500, "积分账户投影未初始化")
		}
		account, accountErr := svc.deps.AdminCreditAccount(store, user.ID)
		if accountErr != nil {
			return usersdto.AdminUserList{}, accountErr
		}
		items = append(items, usersdto.AdminUserListItem{User: user, CreditAccount: account})
	}
	return usersdto.AdminUserList{Items: items, Total: total}, nil
}

// AdminBulkDisableUsers 批量禁用用户：至少保留一个管理员，并吊销被禁用用户会话与写入审计。
func (svc Service) AdminBulkDisableUsers(actor usersdto.Actor, ids []string) (usersdto.AdminBulkDisableResult, error) {
	if err := requireAdminActor(actor); err != nil {
		return usersdto.AdminBulkDisableResult{}, err
	}
	if len(ids) == 0 || len(ids) > 100 {
		return usersdto.AdminBulkDisableResult{}, kernel.BadRequest("批量禁用数量须在 1-100")
	}
	store := svc.store
	disabled := 0
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || id == actor.ID {
			continue
		}
		user, ok, err := usersrepository.NewStore(store).GetUserByID(id)
		if err != nil {
			return result(disabled), err
		}
		if !ok {
			continue
		}
		if user.Role == usersdto.UserRoleAdmin {
			admins, countErr := usersrepository.NewStore(store).CountActiveAdmins()
			if countErr != nil {
				return result(disabled), countErr
			}
			if admins <= 1 {
				continue
			}
		}
		now := kernel.Now()
		if err := store.Transaction(func(tx *gorm.DB) error {
			if user.Role == usersdto.UserRoleAdmin {
				admins, countErr := usersrepository.NewStore(tx).CountActiveAdmins()
				if countErr != nil {
					return countErr
				}
				if admins <= 1 {
					return kernel.Forbidden("至少保留一个管理员")
				}
			}
			if err := usersrepository.NewStore(tx).UpdateUserStatus(user.ID, usersdto.UserStatusBan, now); err != nil {
				return err
			}
			if svc.deps.RevokeUserSessions != nil {
				if err := svc.deps.RevokeUserSessions(context.Background(), tx, user.ID); err != nil {
					return err
				}
			}
			return audit.AppendAdminAudit(tx, actor.ID, "user.ban", "user", user.ID, "批量禁用用户", nil)
		}); err != nil {
			continue
		}
		if svc.deps.ClearSessionCache != nil {
			if err := svc.deps.ClearSessionCache(context.Background(), user.ID); err != nil {
				return result(disabled), err
			}
		}
		disabled++
	}
	return usersdto.AdminBulkDisableResult{Disabled: disabled}, nil
}

func result(disabled int) usersdto.AdminBulkDisableResult {
	return usersdto.AdminBulkDisableResult{Disabled: disabled}
}
