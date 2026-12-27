package application

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminListUsers 管理端用户分页列表；密码字段一律清空，算力账户优先走批量端口投影消除 N+1。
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
	if len(users) == 0 {
		return usersdto.AdminUserList{Items: items, Total: total}, nil
	}
	if svc.deps.BatchAdminCreditAccounts != nil {
		userIDs := make([]string, len(users))
		for i, user := range users {
			userIDs[i] = user.ID
		}
		accountsByUser, batchErr := svc.deps.BatchAdminCreditAccounts(store, userIDs)
		if batchErr != nil {
			return usersdto.AdminUserList{}, batchErr
		}
		for _, user := range users {
			user.Password = ""
			items = append(items, usersdto.AdminUserListItem{User: user, CreditAccount: accountsByUser[user.ID]})
		}
		return usersdto.AdminUserList{Items: items, Total: total}, nil
	}
	if svc.deps.AdminCreditAccount == nil {
		return usersdto.AdminUserList{}, kernel.NewAppError(500, "积分账户投影未初始化")
	}
	for _, user := range users {
		user.Password = ""
		account, accountErr := svc.deps.AdminCreditAccount(store, user.ID)
		if accountErr != nil {
			return usersdto.AdminUserList{}, accountErr
		}
		items = append(items, usersdto.AdminUserListItem{User: user, CreditAccount: account})
	}
	return usersdto.AdminUserList{Items: items, Total: total}, nil
}

// AdminBulkDisableUsers 批量禁用用户：在单个事务与管理员保护锁内原子完成全部目标禁用、
// 至少保留一名活跃管理员复核、活跃 Agent Run 取消、会话吊销与管理审计；
// 任一事务内失败（含 DB/审计/运行取消/最后管理员保护）整批回滚并显式向上返回错误，绝不静默返回部分成功；
// 事务提交后非阻塞通知停止进程并清理会话缓存（失败只记录告警，不推翻已提交状态）。
func (svc Service) AdminBulkDisableUsers(ctx context.Context, actor usersdto.Actor, ids []string) (usersdto.AdminBulkDisableResult, error) {
	if err := requireAdminActor(actor); err != nil {
		return usersdto.AdminBulkDisableResult{}, err
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
	}
	if len(ids) == 0 || len(ids) > 100 {
		return usersdto.AdminBulkDisableResult{}, kernel.BadRequest("批量禁用数量须在 1-100")
	}
	seen := make(map[string]struct{}, len(ids))
	targets := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || id == actor.ID {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		targets = append(targets, id)
	}
	if len(targets) == 0 {
		return usersdto.AdminBulkDisableResult{}, nil
	}
	// 固定按 ID 升序逐行加锁，消除批量并发禁用交错锁序死锁。
	sort.Strings(targets)

	type disabledTarget struct {
		userID string
		runIDs []string
	}
	disabledTargets := make([]disabledTarget, 0, len(targets))
	now := kernel.Now()
	if err := svc.store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 所有可能减少活跃管理员的写入共用同一事务锁，避免并发降级/禁用/删除击穿最后管理员保护。
		if err := usersrepository.LockActiveAdminGuardTx(tx); err != nil {
			return err
		}
		repo := usersrepository.NewStore(tx).WithContext(ctx)
		for _, id := range targets {
			// 统一锁序：管理员保护锁 → 用户行 FOR UPDATE 锁，再读取与状态变更。
			if lockErr := userssvc.LockUserTx(tx, id); lockErr != nil {
				if errors.Is(lockErr, gorm.ErrRecordNotFound) {
					continue
				}
				return lockErr
			}
			user, ok, err := repo.GetUserByID(id)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if user.Role == usersdto.UserRoleAdmin && user.Status == usersdto.UserStatusActive {
				others, countErr := repo.CountActiveAdminsExcept(id)
				if countErr != nil {
					return countErr
				}
				if others <= 0 {
					return kernel.Forbidden("至少保留一个管理员")
				}
			}
			if err := repo.UpdateUserStatus(user.ID, usersdto.UserStatusBan, now); err != nil {
				return err
			}
			var runIDs []string
			if svc.deps.SuspendUserRunsTx != nil {
				ids, err := svc.deps.SuspendUserRunsTx(ctx, tx, user.ID)
				if err != nil {
					return err
				}
				runIDs = ids
			}
			if svc.deps.RevokeUserSessions != nil {
				if err := svc.deps.RevokeUserSessions(ctx, tx, user.ID); err != nil {
					return err
				}
			}
			if err := audit.AppendAdminAudit(tx, actor.ID, "user.ban", "user", user.ID, "批量禁用用户", nil); err != nil {
				return err
			}
			disabledTargets = append(disabledTargets, disabledTarget{userID: user.ID, runIDs: runIDs})
		}
		return nil
	}); err != nil {
		return usersdto.AdminBulkDisableResult{}, err
	}

	// 事务已原子提交：后续停止进程与清缓存使用脱离请求取消但带 5s 超时的上下文，失败只记录告警，绝不推翻已提交禁用状态。
	postCtx, postCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer postCancel()
	for _, target := range disabledTargets {
		if len(target.runIDs) > 0 && svc.deps.StopUserRuns != nil {
			if stopErr := svc.deps.StopUserRuns(postCtx, target.userID, target.runIDs); stopErr != nil {
				slog.Warn("stop agent runs after bulk disable failed", "user_id", target.userID, "run_count", len(target.runIDs), "err", stopErr)
			}
		}
		if svc.deps.ClearSessionCache != nil {
			if cacheErr := svc.deps.ClearSessionCache(postCtx, target.userID); cacheErr != nil {
				slog.Warn("clear session cache after bulk disable failed; degraded to database-authoritative session checks", "user_id", target.userID, "err", cacheErr)
			}
		}
	}
	return usersdto.AdminBulkDisableResult{Disabled: len(disabledTargets)}, nil
}
