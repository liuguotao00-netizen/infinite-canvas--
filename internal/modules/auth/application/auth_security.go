package application

import (
	"context"
	"strings"

	"gorm.io/gorm"

	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// SetupPassword 登录用户设置或修改密码；成功后吊销其他会话，保留 keepSessionID。
func (svc Service) SetupPassword(ctx context.Context, redisManager *platformredis.Manager, userID string, password string, currentPassword string, keepSessionID string) error {
	store := svc.store
	if err := authsvc.ValidatePassword(password); err != nil {
		return err
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil || !ok {
		return settingssvc.SafeMessageError{Message: "用户不存在"}
	}
	if user.Password != "" {
		if strings.TrimSpace(currentPassword) == "" {
			return settingssvc.SafeMessageError{Message: "请输入当前密码"}
		}
		if authsvc.CompareBcrypt(user.Password, currentPassword) != nil {
			return settingssvc.SafeMessageError{Message: "当前密码错误"}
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
		return authrepository.NewStore(tx).RevokeUserSessions(user.ID, keepSessionID, kernel.Now())
	}); err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, store, redisManager, user.ID, keepSessionID)
}

// BindPhone 绑定或更换手机号。已绑定手机时需先校验原手机验证码（reset 场景）。
func (svc Service) BindPhone(ctx context.Context, redisManager *platformredis.Manager, userID string, newPhone string, newCode string, oldCode string) error {
	store := svc.store
	newPhone, err := authsvc.NormalizePhone(newPhone)
	if err != nil {
		return err
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil || !ok {
		return settingssvc.SafeMessageError{Message: "用户不存在"}
	}
	if existing, taken, err := userssvc.FindAuthAccountByPhone(store, newPhone); err != nil {
		return err
	} else if taken && existing.ID != userID {
		return settingssvc.SafeMessageError{Message: "手机号已被其他账号使用"}
	}
	if strings.TrimSpace(user.Phone) != "" {
		if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneReset, user.Phone, oldCode); err != nil {
			return settingssvc.SafeMessageError{Message: "原手机号验证码错误或已过期"}
		}
	}
	if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneBind, newPhone, newCode); err != nil {
		return err
	}
	return userssvc.UpdateAuthAccountPhone(store, user.ID, newPhone, kernel.Now())
}

// DeleteAccount 注销账号：验证码确认后禁用并释放手机号。
func (svc Service) DeleteAccount(ctx context.Context, redisManager *platformredis.Manager, userID string, code string) error {
	store := svc.store
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil || !ok {
		return settingssvc.SafeMessageError{Message: "用户不存在"}
	}
	if strings.TrimSpace(user.Phone) == "" {
		return settingssvc.SafeMessageError{Message: "请先绑定手机号后再注销"}
	}
	if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneReset, user.Phone, code); err != nil {
		return err
	}
	user.Status = userssvc.AuthStatusBan
	user.Phone = ""
	user.Username = user.Username + "_deleted_" + user.ID[len(user.ID)-6:]
	user.Password = ""
	user.UpdatedAt = kernel.Now()
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.UpdateAuthAccountFields(tx, user.ID, map[string]any{
			"status":     user.Status,
			"phone":      user.Phone,
			"username":   user.Username,
			"password":   "",
			"updated_at": user.UpdatedAt,
		}); err != nil {
			return err
		}
		return authrepository.NewStore(tx).RevokeUserSessions(user.ID, "", kernel.Now())
	}); err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, store, redisManager, user.ID, "")
}
