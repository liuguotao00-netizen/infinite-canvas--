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
	if !authdto.ValidVerificationScene(scene) || scene.BoundUserOnly() {
		return "", 0, kernel.BadRequest("无效的验证码场景")
	}
	return svc.sendSmsCode(ctx, redisManager, scene, phone, captchaID, captchaCode, meta)
}

// sendSmsCode 是公开发送与「发送到已绑定手机」共用的实现；入口层负责场景准入。
func (svc Service) sendSmsCode(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, captchaID string, captchaCode string, meta authservice.SessionMeta) (requestID string, retryAfter int, err error) {
	store := svc.store
	phone, err = authservice.NormalizePhone(phone)
	if err != nil {
		return "", 0, err
	}
	settings, err := settingssvc.ReadAuthSettings(store)
	if err != nil {
		return "", 0, err
	}
	if !settings.SmsEnabled {
		return "", 0, kernel.Forbidden("短信登录未开启")
	}
	auth := settings.Sms
	if err := assertSmsAllowed(auth, phone, meta.IP); err != nil {
		return "", 0, err
	}
	if !authservice.VerifyCaptchaContext(ctx, redisManager, scene, captchaID, captchaCode) {
		return "", 0, kernel.BadRequest("图形验证码错误")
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
			// 与 reset 场景保持一致：不向匿名发送端点泄露手机号是否已注册，记录风控事件并统一返回成功形态（不实际下发短信）。
			authservice.RecordRiskEventContext(ctx, store, "bind_occupied_phone", userssvc.MaskPhone(phone), meta.IP, meta.DeviceID, string(scene), "绑定手机命中已注册手机号")
			retry := auth.SendIntervalSeconds
			if retry <= 0 {
				retry = 60
			}
			return kernel.PrefixedID("smsreq"), retry, nil
		}
	}
	// 校验全部通过后才原子抢占冷却与配额；之后任一步失败都归还，避免白白消耗配额。
	reservation, err := reserveSmsSend(ctx, store, redisManager, auth, scene, phone, meta.IP, meta.DeviceID)
	if err != nil {
		return "", 0, err
	}
	defer func() {
		if err != nil {
			reservation.Release(ctx)
		}
	}()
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

// normalizeLoginPhone 识别登录标识是否为 11 位大陆手机号形态（仅允许可选 +86 前缀及数字/空格/连字符，
// 避免将含字母的用户名如 user13800138000 误剥离成手机号），再交由 NormalizePhone 统一校验。
func normalizeLoginPhone(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	candidate := strings.TrimPrefix(trimmed, "+86")
	hasDigit := false
	for _, r := range candidate {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case r == ' ' || r == '-':
		default:
			return "", false
		}
	}
	if !hasDigit {
		return "", false
	}
	normalized, err := authservice.NormalizePhone(trimmed)
	if err != nil {
		return "", false
	}
	return normalized, true
}

func (svc Service) loginByPassword(ctx context.Context, redisManager *platformredis.Manager, username string, password string, meta authservice.SessionMeta, requireAdmin bool) (AuthSession, error) {
	store := svc.store
	identifier := strings.TrimSpace(username)
	normalizedPhone, isPhone := normalizeLoginPhone(identifier)
	lockKey := identifier
	logIdentifier := identifier
	if isPhone {
		lockKey = normalizedPhone
		logIdentifier = userssvc.MaskPhone(normalizedPhone)
	}
	lockOpts := authservice.LoginLockOptions{FailClosed: svc.deps.LoginLockFailClosed}
	// 第一层锁定（仅依赖 IP × 提交标识，不查库、不暴露账号与手机号绑定关系）：命中直接返回 429（Redis 不可用 fail-closed 返回 503）。
	if locked, unavailable, msg := authservice.LoginIPLockedWithOptions(ctx, redisManager, lockKey, meta.IP, lockOpts); locked {
		authservice.RecordLoginLogContext(ctx, store, "", logIdentifier, "password", "fail", msg, meta)
		reason := kernel.ReasonRateLimited
		if unavailable {
			reason = kernel.ReasonUnavailable
		}
		appErr := kernel.NewBusinessError(reason, msg)
		appErr.Retryable = true
		return AuthSession{}, appErr
	}
	var (
		account userssvc.AuthAccount
		ok      bool
		err     error
	)
	if isPhone {
		// 11 位大陆手机号仅按绑定手机号查找（新注册/保存已硬禁 11 位手机号形态作为用户名）。
		account, ok, err = userssvc.FindAuthAccountByPhone(store, normalizedPhone)
		if err != nil {
			return AuthSession{}, err
		}
	} else {
		account, ok, err = userssvc.FindAuthAccountByUsername(store, identifier)
		if err != nil {
			return AuthSession{}, err
		}
	}
	if !ok {
		authservice.EqualizePasswordFailure(password)
		authservice.RecordLoginFailureContext(ctx, redisManager, lockKey, meta.IP)
		authservice.RecordLoginLogContext(ctx, store, "", logIdentifier, "password", "fail", "账号或密码错误", meta)
		return AuthSession{}, kernel.Unauthorized("账号或密码错误")
	}
	// 第二层锁定（账号级锁定）：命中时仍执行等耗时 bcrypt，且对外返回与密码错误完全一致的「账号或密码错误」，
	// 彻底消除通过锁定文案或耗时差异反查账号绑定手机号的侧信道。
	if accountLocked, unavailable := authservice.LoginAccountLockedWithOptions(ctx, redisManager, []string{lockKey, account.Username}, lockOpts); accountLocked {
		if unavailable {
			authservice.RecordLoginLogContext(ctx, store, account.ID, account.Username, "password", "fail", "登录安全校验服务暂不可用，请稍后再试", meta)
			appErr := kernel.NewBusinessError(kernel.ReasonUnavailable, "登录安全校验服务暂不可用，请稍后再试")
			appErr.Retryable = true
			return AuthSession{}, appErr
		}
		authservice.EqualizePasswordFailure(password)
		authservice.RecordLoginFailureKeysContext(ctx, redisManager, meta.IP, lockKey, account.Username)
		authservice.RecordLoginLogContext(ctx, store, account.ID, account.Username, "password", "fail", "账号锁定中", meta)
		return AuthSession{}, kernel.Unauthorized("账号或密码错误")
	}
	if account.Password == "" {
		authservice.EqualizePasswordFailure(password)
		authservice.RecordLoginFailureKeysContext(ctx, redisManager, meta.IP, lockKey, account.Username)
		authservice.RecordLoginLogContext(ctx, store, "", logIdentifier, "password", "fail", "账号或密码错误", meta)
		return AuthSession{}, kernel.Unauthorized("账号或密码错误")
	}
	if authservice.CompareBcrypt(account.Password, password) != nil {
		authservice.RecordLoginFailureKeysContext(ctx, redisManager, meta.IP, lockKey, account.Username)
		authservice.RecordLoginLogContext(ctx, store, "", logIdentifier, "password", "fail", "账号或密码错误", meta)
		return AuthSession{}, kernel.Unauthorized("账号或密码错误")
	}
	if account.Status == userssvc.AuthStatusBan {
		authservice.RecordLoginFailureKeysContext(ctx, redisManager, meta.IP, lockKey, account.Username)
		authservice.RecordLoginLogContext(ctx, store, account.ID, account.Username, "password", "fail", "账号已被禁用", meta)
		return AuthSession{}, kernel.Forbidden("账号已被禁用")
	}
	if requireAdmin && account.Role != userssvc.AuthRoleAdmin {
		authservice.RecordLoginFailureKeysContext(ctx, redisManager, meta.IP, lockKey, account.Username)
		authservice.RecordLoginLogContext(ctx, store, account.ID, account.Username, "password", "fail", "需要管理员权限", meta)
		return AuthSession{}, kernel.Forbidden("需要管理员权限")
	}
	authservice.ClearLoginFailureContext(ctx, redisManager, lockKey)
	authservice.ClearLoginIPIdentifierFailureContext(ctx, redisManager, meta.IP, lockKey)
	if account.Username != "" && account.Username != lockKey {
		authservice.ClearLoginFailureContext(ctx, redisManager, account.Username)
	}
	if boundPhone := strings.TrimSpace(account.Phone); boundPhone != "" && boundPhone != lockKey {
		authservice.ClearLoginFailureContext(ctx, redisManager, boundPhone)
		authservice.ClearLoginIPIdentifierFailureContext(ctx, redisManager, meta.IP, boundPhone)
	}
	normalizeAuthAccountDefaults(&account)
	now := kernel.Now()
	if err := userssvc.UpdateAuthAccountLastLogin(store, account.ID, now); err != nil {
		return AuthSession{}, err
	}
	account.LastLoginAt = now
	account.UpdatedAt = now
	authservice.RecordLoginLogContext(ctx, store, account.ID, account.Username, "password", "success", "", meta)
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
		return AuthSession{}, kernel.Forbidden("当前未开放注册")
	}
	if !agreed {
		return AuthSession{}, kernel.BadRequest("请先阅读并同意用户协议与隐私政策")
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
	// 先核销短信凭证，通过后再查库判重，彻底封堵匿名批量枚举用户名/手机号。
	if err := ConsumeSmsProofForAction(ctx, redisManager, verifications.SceneRegister, phone, code, smsTicket, meta.DeviceID); err != nil {
		return AuthSession{}, err
	}
	if _, ok, err := userssvc.FindAuthAccountByUsername(store, username); err != nil || ok {
		if err != nil {
			return AuthSession{}, err
		}
		return AuthSession{}, kernel.Conflict("用户名已存在")
	}
	if _, ok, err := userssvc.FindAuthAccountByPhone(store, phone); err != nil || ok {
		if err != nil {
			return AuthSession{}, err
		}
		return AuthSession{}, kernel.Conflict("手机号已被注册")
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
		return AuthSession{}, mapUserUniqueConflict(err)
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
		return AuthSession{}, kernel.Forbidden("短信登录未开启")
	}
	if err := verifySmsCodeOneShot(ctx, redisManager, verifications.SceneLogin, phone, code); err != nil {
		authservice.RecordLoginLogContext(ctx, store, "", userssvc.MaskPhone(phone), "sms", "fail", "验证码错误", meta)
		return AuthSession{}, err
	}
	account, ok, err := userssvc.FindAuthAccountByPhone(store, phone)
	if err != nil {
		return AuthSession{}, err
	}
	if !ok {
		if !settings.AllowRegister {
			return AuthSession{}, kernel.Forbidden("当前未开放注册")
		}
		account, err = svc.createAutoSmsUser(store, phone)
		if err != nil {
			return AuthSession{}, err
		}
	}
	if account.Status == userssvc.AuthStatusBan {
		return AuthSession{}, kernel.Forbidden("账号已被禁用")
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
		return kernel.BadRequest("手机号或验证码错误")
	}
	hash, err := authservice.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := userssvc.UpdateAuthAccountPassword(tx, user.ID, hash, kernel.Now()); err != nil {
			return err
		}
		return authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(user.ID, "", kernel.Now())
	}); err != nil {
		return err
	}
	return authservice.ClearSessionCacheContext(ctx, store, redisManager, user.ID, "")
}

// SendSmsCodeToBoundUser 向当前用户已绑定手机发送验证码（仅 rebind_old/delete_account 专用场景）。
func (svc Service) SendSmsCodeToBoundUser(ctx context.Context, redisManager *platformredis.Manager, userID string, scene verifications.VerificationScene, captchaID string, captchaCode string, meta authservice.SessionMeta) (requestID string, retryAfter int, err error) {
	store := svc.store
	if !scene.BoundUserOnly() {
		return "", 0, kernel.BadRequest("无效的验证码场景")
	}
	user, ok, err := userssvc.FindAuthAccountByID(store, userID)
	if err != nil {
		return "", 0, err
	}
	if !ok || strings.TrimSpace(user.Phone) == "" {
		return "", 0, kernel.BadRequest("尚未绑定手机号")
	}
	return svc.sendSmsCode(ctx, redisManager, scene, user.Phone, captchaID, captchaCode, meta)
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
		return user, mapUserUniqueConflict(err)
	}
	if err := svc.ensureSignupBonus(store, user.ID); err != nil {
		_ = userssvc.DeleteAuthAccount(store, user.ID)
		return userssvc.AuthAccount{}, err
	}
	return user, nil
}
