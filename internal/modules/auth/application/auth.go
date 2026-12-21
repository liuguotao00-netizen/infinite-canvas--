package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"gorm.io/gorm"

	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// EnsureDefaultAdmin 按环境配置初始化默认管理员，并在管理员缺少手机号时补写。
func (svc Service) EnsureDefaultAdmin() error {
	store := svc.store
	if strings.TrimSpace(config.Cfg.AdminUsername) == "" || strings.TrimSpace(config.Cfg.AdminPassword) == "" {
		return nil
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
			Username:          strings.TrimSpace(config.Cfg.AdminUsername),
			Password:          hash,
			Phone:             phone,
			Role:              userssvc.AuthRoleAdmin,
			Status:            userssvc.AuthStatusActive,
			PasswordUpdatedAt: kernel.Now(),
			CreatedAt:         kernel.Now(),
			UpdatedAt:         kernel.Now(),
		})
		return err
	}
	adminUser, ok, err := userssvc.FindAuthAccountByUsername(store, strings.TrimSpace(config.Cfg.AdminUsername))
	if err != nil {
		return err
	}
	if !ok || strings.TrimSpace(adminUser.Phone) != "" || phone == "" {
		return nil
	}
	if occupied, exists, err := userssvc.FindAuthAccountByPhone(store, phone); err != nil {
		return err
	} else if exists && occupied.ID != adminUser.ID {
		slog.Warn(fmt.Sprintf("WARNING: ADMIN_PHONE %s 已被其他账号占用，跳过管理员手机号补写", phone))
		return nil
	}
	now := kernel.Now()
	if err := userssvc.UpdateAuthAccountPhone(store, adminUser.ID, phone, now); err != nil {
		return err
	}
	return nil
}

// SaveUser 校验并保存用户；密码仅在显式传入时更新，返回结果不回传密码哈希。
// 更新已有用户时，账号写入、会话记录撤销与审计在同一事务内提交；缓存失效在提交后执行。
func (svc Service) SaveUser(ctx context.Context, redisManager *platformredis.Manager, actorID string, user userssvc.AuthAccount, password string) (userssvc.AuthAccount, error) {
	var saved userssvc.AuthAccount
	revokeSessions := strings.TrimSpace(user.ID) != ""
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		result, saveErr := svc.saveUserWithStore(tx, user, password)
		if saveErr != nil {
			return saveErr
		}
		saved = result
		if revokeSessions {
			if err := authrepository.NewStore(tx).RevokeUserSessions(saved.ID, "", kernel.Now()); err != nil {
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
	if revokeSessions {
		if cacheErr := authsvc.ClearSessionCacheContext(ctx, svc.store, redisManager, saved.ID, ""); cacheErr != nil {
			return saved, cacheErr
		}
	}
	return saved, nil
}

func (svc Service) saveUserWithStore(store *gorm.DB, user userssvc.AuthAccount, password string) (userssvc.AuthAccount, error) {
	isCreate := user.ID == ""
	if !isCreate {
		if saved, ok, err := userssvc.FindAuthAccountByID(store, user.ID); err == nil && ok && strings.TrimSpace(user.Username) == "" {
			user.Username = saved.Username
		}
	}
	var err error
	user.Username, err = authsvc.ValidateAccountName(user.Username)
	if err != nil {
		return user, err
	}
	user.Phone = strings.TrimSpace(user.Phone)
	if user.Phone != "" {
		normalized, err := authsvc.NormalizePhone(user.Phone)
		if err != nil {
			return user, err
		}
		user.Phone = normalized
		if existing, ok, err := userssvc.FindAuthAccountByPhone(store, user.Phone); err != nil {
			return user, err
		} else if ok && existing.ID != user.ID {
			return user, settingssvc.SafeMessageError{Message: "手机号已被占用"}
		}
	}
	if user.Role == "" || user.Role == userssvc.AuthRoleGuest {
		user.Role = userssvc.AuthRoleUser
	}
	if user.Status == "" {
		user.Status = userssvc.AuthStatusActive
	}
	if saved, ok, err := userssvc.FindAuthAccountByUsername(store, user.Username); err != nil {
		return user, err
	} else if ok && saved.ID != user.ID {
		return user, settingssvc.SafeMessageError{Message: "用户名已存在"}
	}
	if isCreate {
		user.ID = kernel.PrefixedID("user")
		user.CreatedAt = kernel.Now()
	} else if saved, ok, err := userssvc.FindAuthAccountByID(store, user.ID); err != nil {
		return user, err
	} else if ok {
		user.CreatedAt = saved.CreatedAt
		user.Password = saved.Password
		if user.Phone == "" {
			user.Phone = saved.Phone
		}
		user.AvatarURL = saved.AvatarURL
		user.Extra = saved.Extra
		user.LastLoginAt = saved.LastLoginAt
		user.PasswordUpdatedAt = saved.PasswordUpdatedAt
		user.MembershipUntil = saved.MembershipUntil
		if strings.TrimSpace(user.UserGroup) == "" {
			user.UserGroup = saved.UserGroup
		}
	}
	if strings.TrimSpace(user.UserGroup) == "" {
		user.UserGroup = userssvc.DefaultUserGroupCode
	}
	passwordChanged := false
	if password != "" {
		if err := authsvc.ValidatePassword(password); err != nil {
			return user, err
		}
		hash, err := authsvc.HashPassword(password)
		if err != nil {
			return user, err
		}
		user.Password = hash
		user.PasswordUpdatedAt = kernel.Now()
		passwordChanged = true
	}
	if isCreate && user.Password == "" {
		return user, settingssvc.SafeMessageError{Message: "密码不能为空"}
	}
	user.UpdatedAt = kernel.Now()
	if isCreate {
		created, err := userssvc.CreateAuthAccount(store, user)
		created.Password = ""
		return created, err
	}
	fields := map[string]any{
		"username":   user.Username,
		"phone":      user.Phone,
		"role":       user.Role,
		"status":     user.Status,
		"user_group": user.UserGroup,
		"updated_at": user.UpdatedAt,
	}
	if passwordChanged {
		fields["password"] = user.Password
		fields["password_updated_at"] = user.PasswordUpdatedAt
	}
	if err := userssvc.UpdateAuthAccountFields(store, user.ID, fields); err != nil {
		return user, err
	}
	user.Password = ""
	return user, nil
}

// GuestUser 返回未登录访客的公开用户投影。
func GuestUser() AuthUser {
	return AuthUser{ID: "", Username: "guest", Role: userprincipal.UserRole(userssvc.AuthRoleGuest)}
}

// DeleteUser 删除用户、撤销会话记录并写审计，同一事务提交或回滚；缓存失效在提交后执行。
// 不级联清除资产或账务数据。
func (svc Service) DeleteUser(ctx context.Context, redisManager *platformredis.Manager, actorID, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return kernel.BadRequest("用户不存在")
	}
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		if err := authrepository.NewStore(tx).RevokeUserSessions(id, "", kernel.Now()); err != nil {
			return err
		}
		if err := userssvc.DeleteAuthAccount(tx, id); err != nil {
			return err
		}
		if strings.TrimSpace(actorID) != "" {
			return audit.AppendAdminAudit(tx, actorID, "user.delete", "user", id, "删除用户", nil)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, svc.store, redisManager, id, "")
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
