package application

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// mapUserUniqueConflict 将 PostgreSQL 唯一约束冲突（23505）映射为明确 409 冲突错误，
// 特别处理 idx_users_phone_unique 并发绑号防串号。
func mapUserUniqueConflict(err error) error {
	if err == nil || !database.IsUniqueViolation(err) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.ConstraintName == "idx_users_phone_unique" || strings.Contains(pgErr.ConstraintName, "phone"):
			return kernel.Conflict("手机号已被绑定")
		case strings.Contains(pgErr.ConstraintName, "username"):
			return kernel.Conflict("用户名已存在")
		}
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "idx_users_phone_unique") || strings.Contains(lower, "phone") {
		return kernel.Conflict("手机号已被绑定")
	}
	if strings.Contains(lower, "username") {
		return kernel.Conflict("用户名已存在")
	}
	return kernel.Conflict("用户信息冲突，请重试")
}

// EnsureDefaultAdmin 按环境配置初始化默认管理员，并在管理员缺少手机号时补写。
func (svc Service) EnsureDefaultAdmin() error {
	store := svc.store
	if strings.TrimSpace(config.Cfg.AdminUsername) == "" || strings.TrimSpace(config.Cfg.AdminPassword) == "" {
		return nil
	}
	adminUsername, err := authsvc.ValidateAccountName(config.Cfg.AdminUsername)
	if err != nil {
		return err
	}
	authsvc.WarnDefaultSecurityConfig()
	phone := strings.TrimSpace(config.Cfg.AdminPhone)
	hash, err := authsvc.HashPassword(config.Cfg.AdminPassword)
	if err != nil {
		return err
	}
	hasAdmin, err := userssvc.HasAdminAccount(store)
	if err != nil {
		return err
	}
	if !hasAdmin {
		_, err = userssvc.CreateAuthAccount(store, userssvc.AuthAccount{
			ID:                kernel.PrefixedID("user"),
			Username:          adminUsername,
			Password:          hash,
			Phone:             phone,
			Role:              userssvc.AuthRoleAdmin,
			Status:            userssvc.AuthStatusActive,
			PasswordUpdatedAt: kernel.Now(),
			CreatedAt:         kernel.Now(),
			UpdatedAt:         kernel.Now(),
		})
		return mapUserUniqueConflict(err)
	}
	adminUser, ok, err := userssvc.FindAuthAccountByUsername(store, adminUsername)
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(adminUser.Phone) != "" || phone == "" {
		return nil
	}
	if occupied, exists, err := userssvc.FindAuthAccountByPhone(store, phone); err != nil {
		return err
	} else if exists && occupied.ID != adminUser.ID {
		slog.Warn("ADMIN_PHONE 已被其他账号占用，跳过管理员手机号补写", "phone", userssvc.MaskPhone(phone))
		return nil
	}
	now := kernel.Now()
	if err := userssvc.UpdateAuthAccountPhone(store, adminUser.ID, phone, now); err != nil {
		return err
	}
	return nil
}

// SaveUser 校验并保存用户；密码仅在显式传入时更新，返回结果不回传密码哈希。
// 更新已有用户时，仅在修改密码、置非活跃状态或管理员降级时才撤销会话；停用账号时在同一事务内取消活跃 Agent Run。
// 账号写入、运行取消、会话撤销与审计在同一事务内提交，事务内先取管理员保护锁；缓存失效与停止进程通知在提交后执行。
func (svc Service) SaveUser(ctx context.Context, redisManager *platformredis.Manager, actorID string, user userssvc.AuthAccount, password string) (userssvc.AuthAccount, error) {
	var saved userssvc.AuthAccount
	var revokeSessions bool
	var runIDs []string
	isCreate := strings.TrimSpace(user.ID) == ""
	err := svc.store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if !isCreate {
			if err := userssvc.LockActiveAdminGuardTx(tx); err != nil {
				return err
			}
			if err := userssvc.LockUserTx(tx, user.ID); err != nil {
				return err
			}
		}
		result, shouldRevoke, shouldSuspend, saveErr := svc.saveUserWithStore(tx, strings.TrimSpace(actorID), user, password)
		if saveErr != nil {
			return saveErr
		}
		saved = result
		revokeSessions = shouldRevoke
		if shouldSuspend && svc.deps.SuspendUserRunsTx != nil {
			ids, err := svc.deps.SuspendUserRunsTx(ctx, tx, saved.ID)
			if err != nil {
				return err
			}
			runIDs = ids
		}
		if revokeSessions {
			if err := authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(saved.ID, "", kernel.Now()); err != nil {
				return err
			}
		}
		if strings.TrimSpace(actorID) != "" {
			return audit.AppendAdminAudit(tx, actorID, "user.save", "user", saved.ID, "保存用户", map[string]any{
				"role": saved.Role, "status": saved.Status,
			})
		}
		return nil
	})
	if err != nil {
		return saved, err
	}
	svc.stopUserRuns(ctx, saved.ID, runIDs)
	if revokeSessions {
		if cacheErr := authsvc.ClearSessionCacheContext(ctx, svc.store, redisManager, saved.ID, ""); cacheErr != nil {
			return saved, cacheErr
		}
	}
	return saved, nil
}

func (svc Service) saveUserWithStore(store *gorm.DB, actorID string, user userssvc.AuthAccount, password string) (userssvc.AuthAccount, bool, bool, error) {
	isCreate := strings.TrimSpace(user.ID) == ""
	var existingSaved userssvc.AuthAccount
	if !isCreate {
		saved, ok, err := userssvc.FindAuthAccountByID(store, user.ID)
		if err != nil {
			return user, false, false, err
		}
		if !ok {
			return user, false, false, kernel.NotFound("用户不存在")
		}
		existingSaved = saved
		if strings.TrimSpace(user.Username) == "" {
			user.Username = saved.Username
		}
	}
	var err error
	user.Username, err = authsvc.ValidateAccountName(user.Username)
	if err != nil {
		return user, false, false, err
	}
	user.DisplayName, err = authsvc.ValidateDisplayName(user.DisplayName, true)
	if err != nil {
		return user, false, false, err
	}
	user.Phone = strings.TrimSpace(user.Phone)
	if user.Phone != "" {
		normalized, err := authsvc.NormalizePhone(user.Phone)
		if err != nil {
			return user, false, false, err
		}
		user.Phone = normalized
		if existing, ok, err := userssvc.FindAuthAccountByPhone(store, user.Phone); err != nil {
			return user, false, false, err
		} else if ok && existing.ID != user.ID {
			return user, false, false, kernel.Conflict("手机号已被绑定")
		}
	}
	if user.Role == "" || user.Role == userssvc.AuthRoleGuest {
		user.Role = userssvc.AuthRoleUser
	}
	if user.Status == "" {
		user.Status = userssvc.AuthStatusActive
	}
	if saved, ok, err := userssvc.FindAuthAccountByUsername(store, user.Username); err != nil {
		return user, false, false, err
	} else if ok && saved.ID != user.ID {
		return user, false, false, kernel.Conflict("用户名已存在")
	}
	if isCreate {
		user.ID = kernel.PrefixedID("user")
		user.CreatedAt = kernel.Now()
	} else {
		// 安全守卫：禁止禁用/降级当前操作管理员自己，且系统至少保留一个可用管理员。
		if actorID != "" && actorID == user.ID {
			if user.Status != userssvc.AuthStatusActive {
				return user, false, false, kernel.BadRequest("不能禁用当前登录管理员")
			}
			if user.Role != userssvc.AuthRoleAdmin {
				return user, false, false, kernel.BadRequest("不能取消当前登录管理员权限")
			}
		}
		wasActiveAdmin := existingSaved.Role == userssvc.AuthRoleAdmin && existingSaved.Status == userssvc.AuthStatusActive
		willBeActiveAdmin := user.Role == userssvc.AuthRoleAdmin && user.Status == userssvc.AuthStatusActive
		if wasActiveAdmin && !willBeActiveAdmin {
			otherAdmins, err := userssvc.CountActiveAdminsExcept(store, user.ID)
			if err != nil {
				return user, false, false, err
			}
			if otherAdmins <= 0 {
				return user, false, false, kernel.BadRequest("系统至少保留一个可用管理员")
			}
		}
		user.CreatedAt = existingSaved.CreatedAt
		user.Password = existingSaved.Password
		if user.Phone == "" {
			user.Phone = existingSaved.Phone
		}
		user.AvatarURL = existingSaved.AvatarURL
		user.Extra = existingSaved.Extra
		user.LastLoginAt = existingSaved.LastLoginAt
		user.PasswordUpdatedAt = existingSaved.PasswordUpdatedAt
		user.MembershipUntil = existingSaved.MembershipUntil
		if strings.TrimSpace(user.UserGroup) == "" {
			user.UserGroup = existingSaved.UserGroup
		}
	}
	user.UserGroup = strings.TrimSpace(user.UserGroup)
	if user.UserGroup == "" {
		user.UserGroup = userssvc.DefaultUserGroupCode
	}
	if user.UserGroup != userssvc.DefaultUserGroupCode {
		exists, err := userssvc.UserGroupExists(store, user.UserGroup)
		if err != nil {
			return user, false, false, err
		}
		if !exists {
			return user, false, false, kernel.BadRequest("用户组不存在")
		}
	}
	passwordChanged := false
	if password != "" {
		if err := authsvc.ValidatePassword(password); err != nil {
			return user, false, false, err
		}
		hash, err := authsvc.HashPassword(password)
		if err != nil {
			return user, false, false, err
		}
		user.Password = hash
		user.PasswordUpdatedAt = kernel.Now()
		passwordChanged = true
	}
	if isCreate && user.Password == "" {
		return user, false, false, kernel.BadRequest("密码不能为空")
	}
	user.UpdatedAt = kernel.Now()
	if isCreate {
		created, err := userssvc.CreateAuthAccount(store, user)
		created.Password = ""
		return created, false, false, mapUserUniqueConflict(err)
	}
	fields := map[string]any{
		"username":     user.Username,
		"display_name": user.DisplayName,
		"phone":        user.Phone,
		"role":         user.Role,
		"status":       user.Status,
		"user_group":   user.UserGroup,
		"updated_at":   user.UpdatedAt,
	}
	if passwordChanged {
		fields["password"] = user.Password
		fields["password_updated_at"] = user.PasswordUpdatedAt
	}
	if err := userssvc.UpdateAuthAccountFields(store, user.ID, fields); err != nil {
		return user, false, false, mapUserUniqueConflict(err)
	}
	user.Password = ""
	statusDeactivated := user.Status != userssvc.AuthStatusActive && existingSaved.Status != user.Status
	adminDemoted := existingSaved.Role == userssvc.AuthRoleAdmin && user.Role != userssvc.AuthRoleAdmin
	shouldRevoke := passwordChanged || statusDeactivated || adminDemoted
	return user, shouldRevoke, statusDeactivated, nil
}

// GuestUser 返回未登录访客的公开用户投影。
func GuestUser() AuthUser {
	return AuthUser{ID: "", Username: "guest", Role: userprincipal.UserRole(userssvc.AuthRoleGuest)}
}

// DeleteUser 删除用户、撤销会话记录并写审计，同一事务提交或回滚；缓存失效与停止进程通知在提交后执行。
// 事务内顺序与自助注销一致：管理员保护锁 → 复核最后管理员 → 撤销会话 → 删除账号 → 清理 Agent 数据 → 写审计。
// 不级联清除资产或账务数据；禁止删除自己或最后一个可用管理员。
func (svc Service) DeleteUser(ctx context.Context, redisManager *platformredis.Manager, actorID, id string) error {
	id = strings.TrimSpace(id)
	actorID = strings.TrimSpace(actorID)
	if id == "" {
		return kernel.BadRequest("用户不存在")
	}
	if actorID != "" && actorID == id {
		return kernel.BadRequest("不能删除当前登录管理员")
	}
	var runIDs []string
	err := svc.store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := userssvc.LockActiveAdminGuardTx(tx); err != nil {
			return err
		}
		target, ok, err := userssvc.FindAuthAccountByID(tx, id)
		if err != nil {
			return err
		}
		if !ok {
			return kernel.NotFound("用户不存在")
		}
		if target.Role == userssvc.AuthRoleAdmin && target.Status == userssvc.AuthStatusActive {
			otherAdmins, err := userssvc.CountActiveAdminsExcept(tx, id)
			if err != nil {
				return err
			}
			if otherAdmins <= 0 {
				return kernel.BadRequest("系统至少保留一个可用管理员")
			}
		}
		if err := authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(id, "", kernel.Now()); err != nil {
			return err
		}
		if err := userssvc.DeleteAuthAccount(tx, id); err != nil {
			return err
		}
		if svc.deps.PurgeUserDataTx != nil {
			ids, err := svc.deps.PurgeUserDataTx(ctx, tx, id)
			if err != nil {
				return err
			}
			runIDs = ids
		}
		return audit.AppendAdminAudit(tx, actorID, "user.delete", "user", id, "删除用户", nil)
	})
	if err != nil {
		return err
	}
	postCtx, cancel := postCommitContext(ctx)
	defer cancel()
	svc.stopUserRuns(postCtx, id, runIDs)
	svc.clearSessionCacheAfterCommit(postCtx, redisManager, id)
	return nil
}

func (svc Service) buildAuthUser(store *gorm.DB, account userssvc.AuthAccount) (AuthUser, error) {
	group := defaultPublicUserGroup()
	if svc.deps.UserGroup != nil {
		resolved, err := svc.deps.UserGroup(store, account.ID)
		if err != nil {
			return AuthUser{}, err
		}
		group = resolved
	}
	if svc.deps.Credits == nil {
		return AuthUser{}, errors.New("积分账户投影未初始化")
	}
	credits, err := svc.deps.Credits(store, account.ID)
	if err != nil {
		return AuthUser{}, err
	}
	return AuthUser{
		ID:          account.ID,
		Username:    account.Username,
		DisplayName: account.DisplayName,
		PhoneMasked: userssvc.MaskPhone(account.Phone),
		AvatarURL:   account.AvatarURL,
		Role:        userprincipal.UserRole(account.Role),
		Credits:     credits,
		HasPassword: account.Password != "",
		UserGroup:   group,
		CreatedAt:   account.CreatedAt,
		UpdatedAt:   account.UpdatedAt,
	}, nil
}

// LoadAuthUser 按用户 ID 构建会话公开用户投影。
func (svc Service) LoadAuthUser(store *gorm.DB, userID string) (AuthUser, bool, error) {
	account, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil || !ok {
		return AuthUser{}, false, err
	}
	if account.Status == userssvc.AuthStatusBan {
		return AuthUser{}, false, nil
	}
	user, err := svc.buildAuthUser(store, account)
	if err != nil {
		return AuthUser{}, false, err
	}
	return user, true, nil
}

func normalizeAuthAccountDefaults(account *userssvc.AuthAccount) {
	if account.Status == "" {
		account.Status = userssvc.AuthStatusActive
	}
}
