package application

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	authdto "mfncanvas/internal/modules/auth/dto"
	authrepository "mfncanvas/internal/modules/auth/repository"
	authservice "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/modules/auth/service/sms"
	settingssvc "mfncanvas/internal/modules/settings/service"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/platform/secret"
	verifications "mfncanvas/internal/shared/verifications"
)

// SendSmsCode 校验图形码与限流后异步发送短信验证码。
func (svc Service) SendSmsCode(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, captchaID string, captchaCode string, meta authservice.SessionMeta) (requestID string, retryAfter int, err error) {
	store := svc.store
	if !authdto.ValidVerificationScene(scene) {
		return "", 0, settingssvc.SafeMessageError{Message: "无效的验证码场景"}
	}
	phone, err = authservice.NormalizePhone(phone)
	if err != nil {
		return "", 0, err
	}
	settings, err := settingssvc.ReadAuthSettings(store)
	if err != nil {
		return "", 0, err
	}
	if !settings.SmsEnabled {
		return "", 0, settingssvc.SafeMessageError{Message: "短信登录未开启"}
	}
	auth := settings.Sms
	if err := assertSmsRateLimit(ctx, store, redisManager, auth, scene, phone, meta.IP, meta.DeviceID); err != nil {
		return "", 0, err
	}
	if !authservice.CaptchaVerifyContext(ctx, redisManager, scene, captchaID, captchaCode) {
		return "", 0, settingssvc.SafeMessageError{Message: "图形验证码错误"}
	}
	if scene == verifications.SceneReset {
		if _, ok, err := userssvc.FindAuthAccountByPhone(store, phone); err != nil {
			return "", 0, err
		} else if !ok {
			authservice.RecordRiskEventContext(ctx, store, "reset_unknown_phone", userssvc.MaskPhone(phone), meta.IP, meta.DeviceID, string(scene), "找回密码命中未绑定手机号")
			retry := auth.SendIntervalSeconds
			if retry <= 0 {
				retry = 60
			}
			return kernel.PrefixedID("smsreq"), retry, nil
		}
	}
	if scene == verifications.SceneBind {
		if _, ok, err := userssvc.FindAuthAccountByPhone(store, phone); err != nil {
			return "", 0, err
		} else if ok {
			return "", 0, settingssvc.SafeMessageError{Message: "手机号已被占用"}
		}
	}
	code, err := authservice.RandomNumericCode(6)
	if err != nil {
		return "", 0, err
	}
	ttl := auth.CodeTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	if err := storeSmsCode(ctx, redisManager, scene, phone, code, time.Duration(ttl)*time.Second); err != nil {
		return "", 0, err
	}
	interval := auth.SendIntervalSeconds
	if interval <= 0 {
		interval = 60
	}
	_ = authservice.SetSmsCooldownContext(ctx, redisManager, scene, phone, time.Duration(interval)*time.Second)
	authservice.BumpSmsRateLimitContext(ctx, redisManager, phone, meta.IP)
	requestID = kernel.PrefixedID("smsreq")
	cipher, err := secret.EncryptFor(secret.DomainAuthSmsPhone, phone)
	if err != nil {
		return "", 0, err
	}
	record := authdto.SmsSendRecord{
		ID:          kernel.PrefixedID("sms"),
		RequestID:   requestID,
		PhoneMasked: userssvc.MaskPhone(phone),
		PhoneCipher: cipher,
		Scene:       string(scene),
		Status:      authdto.SmsSendStatusPending,
		IP:          meta.IP,
		DeviceID:    meta.DeviceID,
		CreatedAt:   kernel.Now(),
		UpdatedAt:   kernel.Now(),
	}
	if err := authrepository.NewStore(store).SaveSmsSendRecord(record); err != nil {
		return "", 0, err
	}
	payload := sms.QueuePayload{
		RequestID: requestID,
		Phone:     phone,
		Code:      code,
		Scene:     string(scene),
		Provider:  auth.Provider,
	}
	if err := sms.EnqueueContext(ctx, redisManager, payload); err != nil {
		return "", 0, err
	}
	return requestID, interval, nil
}

// LoginByPassword 账号密码登录。
func (svc Service) LoginByPassword(ctx context.Context, redisManager *platformredis.Manager, username string, password string, meta authservice.SessionMeta) (AuthSession, error) {
	return svc.loginByPassword(ctx, redisManager, username, password, meta, false)
}

// AdminLoginByPassword 管理端登录：先校验凭据与管理员角色，再创建会话，避免非管理员产生孤儿会话。
func (svc Service) AdminLoginByPassword(ctx context.Context, redisManager *platformredis.Manager, username string, password string, meta authservice.SessionMeta) (AuthSession, error) {
	return svc.loginByPassword(ctx, redisManager, username, password, meta, true)
}

func (svc Service) loginByPassword(ctx context.Context, redisManager *platformredis.Manager, username string, password string, meta authservice.SessionMeta, requireAdmin bool) (AuthSession, error) {
	store := svc.store
	username = strings.TrimSpace(username)
	if locked, msg := authservice.LoginLockedContext(ctx, redisManager, username, meta.IP); locked {
		authservice.RecordLoginLogContext(ctx, store, "", username, "password", "fail", msg, meta)
		return AuthSession{}, settingssvc.SafeMessageError{Message: msg}
	}
	account, ok, err := userssvc.FindAuthAccountByUsername(store, username)
	if err != nil {
		return AuthSession{}, err
	}
	if !ok {
		authservice.EqualizePasswordFailure(password)
		authservice.RecordLoginFailureContext(ctx, redisManager, username, meta.IP)
		authservice.RecordLoginLogContext(ctx, store, "", username, "password", "fail", "用户名或密码错误", meta)
		return AuthSession{}, settingssvc.SafeMessageError{Message: "用户名或密码错误"}
	}
	if authservice.CompareBcrypt(account.Password, password) != nil {
		authservice.RecordLoginFailureContext(ctx, redisManager, username, meta.IP)
		authservice.RecordLoginLogContext(ctx, store, "", username, "password", "fail", "用户名或密码错误", meta)
		return AuthSession{}, settingssvc.SafeMessageError{Message: "用户名或密码错误"}
	}
	if account.Status == userssvc.AuthStatusBan {
		authservice.RecordLoginLogContext(ctx, store, account.ID, username, "password", "fail", "账号已被禁用", meta)
		return AuthSession{}, settingssvc.SafeMessageError{Message: "账号已被禁用"}
	}
	if requireAdmin && account.Role != userssvc.AuthRoleAdmin {
		authservice.RecordLoginLogContext(ctx, store, account.ID, username, "password", "fail", "需要管理员权限", meta)
		return AuthSession{}, settingssvc.SafeMessageError{Message: "需要管理员权限"}
	}
	authservice.ClearLoginFailureContext(ctx, redisManager, username, meta.IP)
	normalizeAuthAccountDefaults(&account)
	now := kernel.Now()
	if err := userssvc.UpdateAuthAccountLastLogin(store, account.ID, now); err != nil {
		return AuthSession{}, err
	}
	account.LastLoginAt = now
	account.UpdatedAt = now
	authservice.RecordLoginLogContext(ctx, store, account.ID, username, "password", "success", "", meta)
	return svc.newSession(ctx, store, redisManager, account, meta)
}

// VerifySmsAndIssueTicket 验码换票：多步业务先调用本接口，再在注册/找回密码时携带 smsTicket。
func (svc Service) VerifySmsAndIssueTicket(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, code string, meta authservice.SessionMeta) (string, int, error) {
	store := svc.store
	settings, err := settingssvc.ReadAuthSettings(store)
	if err != nil {
		return "", 0, err
	}
	return ExchangeSmsCodeForTicket(ctx, redisManager, scene, phone, code, meta.DeviceID, authservice.SmsCodeTTLSeconds(settings.Sms))
}

// RegisterAccount 用户名+手机号+短信凭证注册。
func (svc Service) RegisterAccount(ctx context.Context, redisManager *platformredis.Manager, username string, password string, phone string, code string, smsTicket string, agreed bool, meta authservice.SessionMeta) (AuthSession, error) {
	store := svc.store
	settings, err := settingssvc.ReadAuthSettings(store)
	if err != nil {
		return AuthSession{}, err
	}
	if !settings.AllowRegister {
		return AuthSession{}, settingssvc.SafeMessageError{Message: "当前未开放注册"}
	}
	if !agreed {
		return AuthSession{}, settingssvc.SafeMessageError{Message: "请先阅读并同意用户协议与隐私政策"}
	}
	phone, err = authservice.NormalizePhone(phone)
	if err != nil {
		return AuthSession{}, err
	}
	if err := authservice.ValidatePassword(password); err != nil {
		return AuthSession{}, err
	}
	username, err = authservice.ValidateAccountName(username)
	if err != nil {
		return AuthSession{}, err
	}
	if _, ok, err := userssvc.FindAuthAccountByUsername(store, username); err != nil || ok {
		if err != nil {
			return AuthSession{}, err
		}
		return AuthSession{}, settingssvc.SafeMessageError{Message: "用户名已存在"}
	}
	if _, ok, err := userssvc.FindAuthAccountByPhone(store, phone); err != nil || ok {
		if err != nil {
			return AuthSession{}, err
		}
		return AuthSession{}, settingssvc.SafeMessageError{Message: "手机号已被注册"}
	}
	if err := ConsumeSmsProofForAction(ctx, redisManager, verifications.SceneRegister, phone, code, smsTicket, meta.DeviceID); err != nil {
		return AuthSession{}, err
	}
	hash, err := authservice.HashPassword(password)
	if err != nil {
		return AuthSession{}, err
	}
	timestamp := kernel.Now()
	user, err := userssvc.CreateAuthAccount(store, userssvc.AuthAccount{
		ID:                kernel.PrefixedID("user"),
		Username:          username,
		Password:          hash,
		Phone:             phone,
		Role:              userssvc.AuthRoleUser,
		Status:            userssvc.AuthStatusActive,
		PasswordUpdatedAt: timestamp,
		CreatedAt:         timestamp,
		UpdatedAt:         timestamp,
	})
	if err != nil {
		return AuthSession{}, err
	}
	if err := svc.ensureSignupBonus(store, user.ID); err != nil {
		_ = userssvc.DeleteAuthAccount(store, user.ID)
		return AuthSession{}, err
	}
	authservice.RecordLoginLogContext(ctx, store, user.ID, username, "register", "success", "", meta)
	return svc.newSession(ctx, store, redisManager, user, meta)
}

// LoginBySms 短信验证码登录，未注册时自动建号。
func (svc Service) LoginBySms(ctx context.Context, redisManager *platformredis.Manager, phone string, code string, meta authservice.SessionMeta) (AuthSession, error) {
	store := svc.store
	phone, err := authservice.NormalizePhone(phone)
	if err != nil {
		return AuthSession{}, err
	}
	settings, err := settingssvc.ReadAuthSettings(store)
	if err != nil {
		return AuthSession{}, err
	}
	if !settings.SmsEnabled {
		return AuthSession{}, settingssvc.SafeMessageError{Message: "短信登录未开启"}
	}
	if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneLogin, phone, code); err != nil {
		authservice.RecordLoginLogContext(ctx, store, "", phone, "sms", "fail", "验证码错误", meta)
		return AuthSession{}, err
	}
	account, ok, err := userssvc.FindAuthAccountByPhone(store, phone)
	if err != nil {
		return AuthSession{}, err
	}
	if !ok {
		if !settings.AllowRegister {
			return AuthSession{}, settingssvc.SafeMessageError{Message: "当前未开放注册"}
		}
		account, err = svc.createAutoSmsUser(store, phone)
		if err != nil {
			return AuthSession{}, err
		}
	}
	if account.Status == userssvc.AuthStatusBan {
		return AuthSession{}, settingssvc.SafeMessageError{Message: "账号已被禁用"}
	}
	now := kernel.Now()
	if err := userssvc.UpdateAuthAccountLastLogin(store, account.ID, now); err != nil {
		return AuthSession{}, err
	}
	account.LastLoginAt = now
	account.UpdatedAt = now
	authservice.RecordLoginLogContext(ctx, store, account.ID, account.Username, "sms", "success", "", meta)
	return svc.newSession(ctx, store, redisManager, account, meta)
}

// ResetPassword 通过短信凭证重置密码；未知手机号不泄露账号是否存在。
func (svc Service) ResetPassword(ctx context.Context, redisManager *platformredis.Manager, phone string, code string, smsTicket string, newPassword string, meta authservice.SessionMeta) error {
	store := svc.store
	phone, err := authservice.NormalizePhone(phone)
	if err != nil {
		return err
	}
	if err := authservice.ValidatePassword(newPassword); err != nil {
		return err
	}
	if err := ConsumeSmsProofForAction(ctx, redisManager, verifications.SceneReset, phone, code, smsTicket, meta.DeviceID); err != nil {
		return err
	}
	user, ok, err := userssvc.FindAuthAccountByPhone(store, phone)
	if err != nil {
		return err
	}
	if !ok {
		authservice.EqualizePasswordFailure(newPassword)
		return settingssvc.SafeMessageError{Message: "手机号或验证码错误"}
	}
	hash, err := authservice.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := userssvc.UpdateAuthAccountPassword(tx, user.ID, hash, kernel.Now()); err != nil {
			return err
		}
		return authrepository.NewStore(tx).RevokeUserSessions(user.ID, "", kernel.Now())
	}); err != nil {
		return err
	}
	return authservice.ClearSessionCacheContext(ctx, store, redisManager, user.ID, "")
}

// SendSmsCodeToBoundUser 向当前用户已绑定手机发送验证码（仅 reset 场景，用于换绑/注销确认）。
func (svc Service) SendSmsCodeToBoundUser(ctx context.Context, redisManager *platformredis.Manager, userID string, scene verifications.VerificationScene, captchaID string, captchaCode string, meta authservice.SessionMeta) (requestID string, retryAfter int, err error) {
	store := svc.store
	if scene != verifications.SceneReset {
		return "", 0, settingssvc.SafeMessageError{Message: "无效的验证码场景"}
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil {
		return "", 0, err
	}
	if !ok || strings.TrimSpace(user.Phone) == "" {
		return "", 0, settingssvc.SafeMessageError{Message: "尚未绑定手机号"}
	}
	return svc.SendSmsCode(ctx, redisManager, scene, user.Phone, captchaID, captchaCode, meta)
}

func (svc Service) createAutoSmsUser(store *gorm.DB, phone string) (userssvc.AuthAccount, error) {
	username := "user_" + strings.ReplaceAll(strings.TrimPrefix(kernel.PrefixedID("tmp"), "tmp-"), "-", "")[:12]
	timestamp := kernel.Now()
	user, err := userssvc.CreateAuthAccount(store, userssvc.AuthAccount{
		ID:        kernel.PrefixedID("user"),
		Username:  username,
		Phone:     phone,
		Role:      userssvc.AuthRoleUser,
		Status:    userssvc.AuthStatusActive,
		CreatedAt: timestamp,
		UpdatedAt: timestamp,
	})
	if err != nil {
		return user, err
	}
	if err := svc.ensureSignupBonus(store, user.ID); err != nil {
		_ = userssvc.DeleteAuthAccount(store, user.ID)
		return userssvc.AuthAccount{}, err
	}
	return user, nil
}
