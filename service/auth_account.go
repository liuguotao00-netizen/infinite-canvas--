package service

import (
	"strings"
	"time"

	"mfncanvas/model"
	"mfncanvas/repository"
	"mfncanvas/service/secret"
	"mfncanvas/service/sms"
)

// SendSmsCode 校验图形码与限流后异步发送短信验证码。
func SendSmsCode(scene model.VerificationScene, phone string, captchaID string, captchaCode string, meta SessionMeta) (requestID string, retryAfter int, err error) {
	if !model.ValidVerificationScene(scene) {
		return "", 0, safeMessageError{message: "无效的验证码场景"}
	}
	phone, err = NormalizePhone(phone)
	if err != nil {
		return "", 0, err
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return "", 0, err
	}
	settings = normalizeSettings(settings)
	if !settings.Public.Auth.Sms.Enabled {
		return "", 0, safeMessageError{message: "短信登录未开启"}
	}
	auth := settings.Private.Auth.Sms
	if err := assertSmsRateLimit(auth, scene, phone, meta.IP, meta.DeviceID); err != nil {
		return "", 0, err
	}
	if !captchaVerify(scene, captchaID, captchaCode) {
		return "", 0, safeMessageError{message: "图形验证码错误"}
	}
	if scene == model.SceneReset {
		if _, ok, err := repository.GetUserByPhone(phone); err != nil {
			return "", 0, err
		} else if !ok {
			recordRiskEvent("reset_unknown_phone", model.MaskPhone(phone), meta.IP, meta.DeviceID, string(scene), "找回密码命中未绑定手机号")
			retry := auth.SendIntervalSeconds
			if retry <= 0 {
				retry = 60
			}
			return newID("smsreq"), retry, nil
		}
	}
	if scene == model.SceneBind {
		if _, ok, err := repository.GetUserByPhone(phone); err != nil {
			return "", 0, err
		} else if ok {
			return "", 0, safeMessageError{message: "手机号已被占用"}
		}
	}
	code, err := randomNumericCode(6)
	if err != nil {
		return "", 0, err
	}
	ttl := auth.CodeTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	if err := storeSmsCode(scene, phone, code, time.Duration(ttl)*time.Second); err != nil {
		return "", 0, err
	}
	interval := auth.SendIntervalSeconds
	if interval <= 0 {
		interval = 60
	}
	_ = setSmsCooldown(scene, phone, time.Duration(interval)*time.Second)
	bumpSmsRateLimit(phone, meta.IP)
	requestID = newID("smsreq")
	cipher, err := secret.Encrypt(phone)
	if err != nil {
		return "", 0, err
	}
	record := model.SmsSendRecord{
		ID:          newID("sms"),
		RequestID:   requestID,
		PhoneMasked: model.MaskPhone(phone),
		PhoneCipher: cipher,
		Scene:       string(scene),
		Status:      model.SmsSendStatusPending,
		IP:          meta.IP,
		DeviceID:    meta.DeviceID,
		CreatedAt:   now(),
		UpdatedAt:   now(),
	}
	if err := repository.SaveSmsSendRecord(record); err != nil {
		return "", 0, err
	}
	payload := sms.QueuePayload{
		RequestID: requestID,
		Phone:     phone,
		Code:      code,
		Scene:     string(scene),
		Provider: auth.Provider,
	}
	if err := sms.Enqueue(payload); err != nil {
		return "", 0, err
	}
	return requestID, interval, nil
}

func captchaVerify(scene model.VerificationScene, id string, code string) bool {
	// 延迟导入避免循环依赖：在 auth_captcha.go
	return verifyCaptcha(scene, id, code)
}

// LoginByPassword 账号密码登录。
func LoginByPassword(username string, password string, meta SessionMeta) (model.AuthSession, error) {
	username = strings.TrimSpace(username)
	if locked, msg := loginLocked(username, meta.IP); locked {
		recordLoginLog("", username, "password", "fail", msg, meta)
		return model.AuthSession{}, safeMessageError{message: msg}
	}
	user, ok, err := repository.GetUserByUsername(username)
	if err != nil {
		return model.AuthSession{}, err
	}
	if !ok || compareBcrypt(user.Password, password) != nil {
		recordLoginFailure(username, meta.IP)
		recordLoginLog("", username, "password", "fail", "用户名或密码错误", meta)
		return model.AuthSession{}, safeMessageError{message: "用户名或密码错误"}
	}
	if user.Status == model.UserStatusBan {
		recordLoginLog(user.ID, username, "password", "fail", "账号已被禁用", meta)
		return model.AuthSession{}, safeMessageError{message: "账号已被禁用"}
	}
	clearLoginFailure(username, meta.IP)
	normalizeUserDefaults(&user)
	user.LastLoginAt = now()
	user.UpdatedAt = now()
	user, err = repository.SaveUser(user)
	if err != nil {
		return model.AuthSession{}, err
	}
	recordLoginLog(user.ID, username, "password", "success", "", meta)
	return newSession(user, meta)
}

// RegisterAccount 用户名+手机号+验证码注册。
func RegisterAccount(username string, password string, phone string, code string, agreed bool, meta SessionMeta) (model.AuthSession, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.AuthSession{}, err
	}
	settings = normalizeSettings(settings)
	if settings.Public.Auth.AllowRegister != nil && !*settings.Public.Auth.AllowRegister {
		return model.AuthSession{}, safeMessageError{message: "当前未开放注册"}
	}
	if !agreed {
		return model.AuthSession{}, safeMessageError{message: "请先阅读并同意用户协议与隐私政策"}
	}
	phone, err = NormalizePhone(phone)
	if err != nil {
		return model.AuthSession{}, err
	}
	if err := verifySmsCode(model.SceneRegister, phone, code); err != nil {
		return model.AuthSession{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return model.AuthSession{}, err
	}
	username = strings.TrimSpace(username)
	if strings.ContainsAny(username, " \t\r\n") || username == "" {
		return model.AuthSession{}, safeMessageError{message: "用户名不能为空且不能包含空格"}
	}
	if _, ok, err := repository.GetUserByUsername(username); err != nil || ok {
		if err != nil {
			return model.AuthSession{}, err
		}
		return model.AuthSession{}, safeMessageError{message: "用户名已存在"}
	}
	if _, ok, err := repository.GetUserByPhone(phone); err != nil || ok {
		if err != nil {
			return model.AuthSession{}, err
		}
		return model.AuthSession{}, safeMessageError{message: "手机号已被注册"}
	}
	hash, err := hashPassword(password)
	if err != nil {
		return model.AuthSession{}, err
	}
	timestamp := now()
	user, err := repository.SaveUser(model.User{
		ID:                newID("user"),
		Username:          username,
		Password:          hash,
		Phone:             phone,
		DisplayName:       model.MaskPhone(phone),
		Role:              model.UserRoleUser,
		Status:            model.UserStatusActive,
		PasswordUpdatedAt: timestamp,
		CreatedAt:         timestamp,
		UpdatedAt:         timestamp,
	})
	if err != nil {
		return model.AuthSession{}, err
	}
	recordLoginLog(user.ID, username, "register", "success", "", meta)
	return newSession(user, meta)
}

// LoginBySms 短信验证码登录，未注册时自动建号。
func LoginBySms(phone string, code string, meta SessionMeta) (model.AuthSession, error) {
	phone, err := NormalizePhone(phone)
	if err != nil {
		return model.AuthSession{}, err
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return model.AuthSession{}, err
	}
	settings = normalizeSettings(settings)
	if !settings.Public.Auth.Sms.Enabled {
		return model.AuthSession{}, safeMessageError{message: "短信登录未开启"}
	}
	if err := verifySmsCode(model.SceneLogin, phone, code); err != nil {
		recordLoginLog("", phone, "sms", "fail", "验证码错误", meta)
		return model.AuthSession{}, err
	}
	user, ok, err := repository.GetUserByPhone(phone)
	if err != nil {
		return model.AuthSession{}, err
	}
	if !ok {
		if settings.Public.Auth.AllowRegister != nil && !*settings.Public.Auth.AllowRegister {
			return model.AuthSession{}, safeMessageError{message: "当前未开放注册"}
		}
		user, err = createAutoSmsUser(phone)
		if err != nil {
			return model.AuthSession{}, err
		}
	}
	if user.Status == model.UserStatusBan {
		return model.AuthSession{}, safeMessageError{message: "账号已被禁用"}
	}
	user.LastLoginAt = now()
	user.UpdatedAt = now()
	user, err = repository.SaveUser(user)
	if err != nil {
		return model.AuthSession{}, err
	}
	recordLoginLog(user.ID, user.Username, "sms", "success", "", meta)
	return newSession(user, meta)
}

// ResetPassword 通过短信验证码重置密码。
func ResetPassword(phone string, code string, newPassword string, meta SessionMeta) error {
	phone, err := NormalizePhone(phone)
	if err != nil {
		return err
	}
	if err := verifySmsCode(model.SceneReset, phone, code); err != nil {
		return err
	}
	user, ok, err := repository.GetUserByPhone(phone)
	if err != nil {
		return err
	}
	if !ok {
		return safeMessageError{message: "验证码错误或已过期"}
	}
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := repository.UpdateUserPassword(user.ID, hash, now()); err != nil {
		return err
	}
	_ = RevokeUserSessions(user.ID, "")
	return nil
}

// SendSmsCodeToBoundUser 向当前用户已绑定手机发送验证码（仅 reset 场景，用于换绑/注销确认）。
func SendSmsCodeToBoundUser(userID string, scene model.VerificationScene, captchaID string, captchaCode string, meta SessionMeta) (requestID string, retryAfter int, err error) {
	if scene != model.SceneReset {
		return "", 0, safeMessageError{message: "无效的验证码场景"}
	}
	user, ok, err := repository.GetUserByID(userID)
	if err != nil {
		return "", 0, err
	}
	if !ok || strings.TrimSpace(user.Phone) == "" {
		return "", 0, safeMessageError{message: "尚未绑定手机号"}
	}
	return SendSmsCode(scene, user.Phone, captchaID, captchaCode, meta)
}

func createAutoSmsUser(phone string) (model.User, error) {
	username := "user_" + strings.ReplaceAll(strings.TrimPrefix(newID("tmp"), "tmp-"), "-", "")[:12]
	timestamp := now()
	return repository.SaveUser(model.User{
		ID:          newID("user"),
		Username:    username,
		Phone:       phone,
		DisplayName: model.MaskPhone(phone),
		Role:        model.UserRoleUser,
		Status:      model.UserStatusActive,
		CreatedAt:   timestamp,
		UpdatedAt:   timestamp,
	})
}
