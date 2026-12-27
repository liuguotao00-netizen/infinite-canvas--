package application

import (
	"context"
	"log/slog"
	"strings"

	"gorm.io/gorm"

	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// SetupPassword 登录用户设置或修改密码；成功后吊销其他会话，保留 keepSessionID。
func (svc Service) SetupPassword(ctx context.Context, redisManager *platformredis.Manager, userID string, password string, currentPassword string, keepSessionID string) error {
	store := svc.store.WithContext(ctx)
	if err := authsvc.ValidatePassword(password); err != nil {
		return err
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil {
		return err
	}
	if !ok {
		return kernel.NotFound("用户不存在")
	}
	if user.Status != userssvc.AuthStatusActive {
		return kernel.Forbidden("账号已被禁用")
	}
	if user.Password != "" {
		if strings.TrimSpace(currentPassword) == "" {
			return kernel.BadRequest("请输入当前密码")
		}
		if authsvc.CompareBcrypt(user.Password, currentPassword) != nil {
			return kernel.Unauthorized("当前密码错误")
		}
	}
	hash, err := authsvc.HashPassword(password)
	if err != nil {
		return err
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.UpdateAuthAccountPassword(tx, user.ID, hash, kernel.Now()); err != nil {
			return err
		}
		return authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(user.ID, keepSessionID, kernel.Now())
	}); err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, store, redisManager, user.ID, keepSessionID)
}

// BindPhone 绑定或更换手机号。已绑定手机时需先校验原手机验证码（rebind_old 专用场景）；
// 写事务内锁定用户行并复核账号可用状态、原手机号未变更及新手机号未被并发占用，
// 成功后在同一事务内吊销除 keepSessionID 外的其他会话，并清理会话缓存。
func (svc Service) BindPhone(ctx context.Context, redisManager *platformredis.Manager, userID string, newPhone string, newCode string, oldCode string, keepSessionID string) error {
	store := svc.store.WithContext(ctx)
	newPhone, err := authsvc.NormalizePhone(newPhone)
	if err != nil {
		return err
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil {
		return err
	}
	if !ok {
		return kernel.NotFound("用户不存在")
	}
	if user.Status != userssvc.AuthStatusActive {
		return kernel.Forbidden("账号已被禁用")
	}
	if existing, taken, err := userssvc.FindAuthAccountByPhone(store, newPhone); err != nil {
		return err
	} else if taken && existing.ID != userID {
		return kernel.Conflict("手机号已被绑定")
	}
	verifiedOldPhone := strings.TrimSpace(user.Phone)
	if verifiedOldPhone != "" {
		if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneRebindOld, verifiedOldPhone, oldCode); err != nil {
			return kernel.BadRequest("原手机号验证码错误或已过期")
		}
	}
	if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneBind, newPhone, newCode); err != nil {
		return err
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.LockUserTx(tx, user.ID); err != nil {
			return err
		}
		current, exists, findErr := userssvc.FindAuthAccountByID(tx, user.ID)
		if findErr != nil {
			return findErr
		}
		if !exists {
			return kernel.NotFound("用户不存在")
		}
		if current.Status != userssvc.AuthStatusActive {
			return kernel.Forbidden("账号已被禁用")
		}
		if strings.TrimSpace(current.Phone) != verifiedOldPhone {
			return kernel.Conflict("原手机号已变更，请重新验证")
		}
		if existing, taken, phoneErr := userssvc.FindAuthAccountByPhone(tx, newPhone); phoneErr != nil {
			return phoneErr
		} else if taken && existing.ID != current.ID {
			return kernel.Conflict("手机号已被绑定")
		}
		if err := userssvc.UpdateAuthAccountPhone(tx, current.ID, newPhone, kernel.Now()); err != nil {
			return mapUserUniqueConflict(err)
		}
		return authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(current.ID, keepSessionID, kernel.Now())
	}); err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, store, redisManager, user.ID, keepSessionID)
}

// DeleteAccount 注销账号：
// - 已绑定手机号的账号校验一次性短信验证码（delete_account 专用场景）；
// - 未绑定手机号的账号要求提供当前密码并经 bcrypt 校验通过，连续输错接入失败锁定；
// 事务内与管理员删除保持同一顺序：管理员保护锁 → 复核身份与约束 → 撤销会话 → 禁用/释放手机号并清空个人资料 → 清理 Agent 数据；
// C 端自助注销不写入 admin_audit_events，提交后写入结构化安全/风控事件日志。
func (svc Service) DeleteAccount(ctx context.Context, redisManager *platformredis.Manager, userID string, code string, password string) error {
	store := svc.store.WithContext(ctx)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return kernel.NotFound("用户不存在")
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil {
		return err
	}
	if !ok {
		return kernel.NotFound("用户不存在")
	}
	if user.Status != userssvc.AuthStatusActive {
		return kernel.Forbidden("账号已被禁用")
	}
	verifiedPhone := strings.TrimSpace(user.Phone)
	verifiedPasswordHash := ""
	verifyMethod := "sms"
	deleteLockKey := "delete_account:" + userID
	if verifiedPhone != "" {
		if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneDeleteAccount, verifiedPhone, code); err != nil {
			return err
		}
	} else {
		verifyMethod = "password"
		if user.Password == "" {
			return kernel.BadRequest("当前账号未设置密码且未绑定手机号，请先设置密码或绑定手机号后再注销")
		}
		if strings.TrimSpace(password) == "" {
			return kernel.BadRequest("请输入当前密码")
		}
		lockOpts := authsvc.LoginLockOptions{FailClosed: svc.deps.LoginLockFailClosed}
		if locked, unavailable := authsvc.LoginAccountLockedWithOptions(ctx, redisManager, []string{deleteLockKey}, lockOpts); locked {
			if unavailable {
				appErr := kernel.NewBusinessError(kernel.ReasonUnavailable, "安全校验服务暂不可用，请稍后再试")
				appErr.Retryable = true
				return appErr
			}
			appErr := kernel.NewBusinessError(kernel.ReasonRateLimited, "密码错误次数过多，请 15 分钟后再试")
			appErr.Retryable = true
			return appErr
		}
		if authsvc.CompareBcrypt(user.Password, password) != nil {
			authsvc.RecordLoginFailureKeysContext(ctx, redisManager, "", deleteLockKey)
			return kernel.Unauthorized("当前密码错误")
		}
		authsvc.ClearLoginFailureContext(ctx, redisManager, deleteLockKey)
		verifiedPasswordHash = user.Password
	}
	now := kernel.Now()
	var runIDs []string
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.LockActiveAdminGuardTx(tx); err != nil {
			return err
		}
		current, ok, err := userssvc.FindAuthAccountByID(tx, userID)
		if err != nil {
			return err
		}
		if !ok {
			return kernel.NotFound("用户不存在")
		}
		if current.Status != userssvc.AuthStatusActive {
			return kernel.Forbidden("账号已被禁用")
		}
		if verifiedPhone != "" {
			if strings.TrimSpace(current.Phone) != verifiedPhone {
				return kernel.Conflict("手机号已变更，请重新验证")
			}
		} else {
			if strings.TrimSpace(current.Phone) != "" {
				return kernel.Conflict("手机号已变更，请重新验证")
			}
			if current.Password == "" || current.Password != verifiedPasswordHash {
				return kernel.Conflict("密码已变更，请重新验证")
			}
		}
		if current.Role == userssvc.AuthRoleAdmin && current.Status == userssvc.AuthStatusActive {
			otherAdmins, err := userssvc.CountActiveAdminsExcept(tx, userID)
			if err != nil {
				return err
			}
			if otherAdmins <= 0 {
				return kernel.BadRequest("系统至少保留一个可用管理员")
			}
		}
		if err := authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(userID, "", kernel.Now()); err != nil {
			return err
		}
		username := current.Username + "_deleted_" + deletedAccountIDSuffix(current.ID)
		if err := userssvc.UpdateAuthAccountFields(tx, userID, map[string]any{
			"status":       userssvc.AuthStatusBan,
			"phone":        "",
			"username":     username,
			"password":     "",
			"display_name": "",
			"avatar_url":   "",
			"wechat_id":    "",
			"extra":        "",
			"updated_at":   now,
		}); err != nil {
			return err
		}
		if svc.deps.PurgeUserDataTx != nil {
			ids, err := svc.deps.PurgeUserDataTx(ctx, tx, userID)
			if err != nil {
				return err
			}
			runIDs = ids
		}
		return nil
	})
	if err != nil {
		return err
	}
	postCtx, cancel := postCommitContext(ctx)
	defer cancel()
	maskedSubject := userID
	if len(maskedSubject) > 32 {
		maskedSubject = maskedSubject[:32]
	}
	authsvc.RecordRiskEventContext(postCtx, svc.store, "user_self_delete", maskedSubject, "", "", verifyMethod, "用户自助注销账号")
	slog.Info("user self deleted account", "user_id", userID, "verify_method", verifyMethod)
	svc.stopUserRuns(postCtx, userID, runIDs)
	svc.clearSessionCacheAfterCommit(postCtx, redisManager, userID)
	return nil
}

// UpdateProfile 当前用户自助修改展示昵称（display_name）：
// 仅校验去首尾空白后为 1～32 个 UTF-8 字符且不含控制字符；允许不同用户重名，不修改唯一登录 username，
// 写事务内锁定用户行并校验账号处于活跃状态，保留现有会话，提交后写结构化安全/风控事件日志并返回最新公开用户投影。
func (svc Service) UpdateProfile(ctx context.Context, userID string, displayName string) (AuthUser, error) {
	store := svc.store.WithContext(ctx)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return AuthUser{}, kernel.NotFound("用户不存在")
	}
	displayName, err := authsvc.ValidateDisplayName(displayName, false)
	if err != nil {
		return AuthUser{}, err
	}
	var updated userssvc.AuthAccount
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.LockUserTx(tx, userID); err != nil {
			return err
		}
		current, ok, err := userssvc.FindAuthAccountByID(tx, userID)
		if err != nil {
			return err
		}
		if !ok {
			return kernel.NotFound("用户不存在")
		}
		if current.Status != userssvc.AuthStatusActive {
			return kernel.Forbidden("账号已被禁用")
		}
		now := kernel.Now()
		if err := userssvc.UpdateAuthAccountDisplayName(tx, current.ID, displayName, now); err != nil {
			return err
		}
		current.DisplayName = displayName
		current.UpdatedAt = now
		updated = current
		return nil
	})
	if err != nil {
		return AuthUser{}, err
	}
	authsvc.RecordRiskEventContext(ctx, svc.store, "user_profile_update", updated.ID, "", "", "profile", "用户自助修改展示昵称")
	slog.Info("user updated profile", "user_id", updated.ID)
	return svc.buildAuthUser(store, updated)
}

func deletedAccountIDSuffix(id string) string {
	if len(id) <= 6 {
		return id
	}
	return id[len(id)-6:]
}
