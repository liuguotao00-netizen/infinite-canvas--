package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

var mainlandPhonePattern = regexp.MustCompile(`^1[3-9]\d{9}$`)

func NormalizePhone(phone string) (string, error) {
	phone = strings.TrimSpace(phone)
	phone = strings.TrimPrefix(phone, "+86")
	phone = strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, phone)
	if !mainlandPhonePattern.MatchString(phone) {
		return "", safeMessageError{message: "手机号格式不正确"}
	}
	return phone, nil
}

func ValidateAccountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", safeMessageError{message: "昵称不能为空"}
	}
	if strings.ContainsAny(name, " \t\r\n") {
		return "", safeMessageError{message: "昵称不能包含空格"}
	}
	length := len([]rune(name))
	if length < 2 || length > 32 {
		return "", safeMessageError{message: "昵称长度为 2～32 个字符"}
	}
	return name, nil
}

func ValidatePassword(password string) error {
	password = strings.TrimSpace(password)
	if len(password) < 8 {
		return safeMessageError{message: "密码至少 8 位"}
	}
	var hasLetter, hasDigit bool
	for _, r := range password {
		if unicode.IsLetter(r) {
			hasLetter = true
		}
		if unicode.IsDigit(r) {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return safeMessageError{message: "密码需同时包含字母和数字"}
	}
	return nil
}

func SessionMetaFromRequest(ip string, userAgent string, deviceID string, deviceName string) SessionMeta {
	return SessionMeta{
		IP:         strings.TrimSpace(ip),
		UserAgent:  userAgent,
		DeviceID:   strings.TrimSpace(deviceID),
		DeviceName: strings.TrimSpace(deviceName),
	}
}

func ClientIP(remoteAddr string, forwardedFor string) string {
	for _, part := range strings.Split(forwardedFor, ",") {
		ip := strings.TrimSpace(part)
		if ip != "" {
			return ip
		}
	}
	if strings.Contains(remoteAddr, ":") {
		return strings.TrimSuffix(strings.TrimPrefix(remoteAddr, "["), "]")
	}
	return remoteAddr
}

func recordLoginLog(userID string, username string, method string, result string, reason string, meta SessionMeta) {
	_ = repository.SaveLoginLog(model.LoginLog{
		ID:        newID("loginlog"),
		UserID:    userID,
		Username:  username,
		Method:    method,
		Result:    result,
		Reason:    reason,
		IP:        meta.IP,
		UserAgent: truncate(meta.UserAgent, 512),
		CreatedAt: now(),
	})
}

func recordRiskEvent(eventType string, phoneMasked string, ip string, deviceID string, scene string, detail string) {
	_ = repository.SaveRiskEvent(model.RiskEvent{
		ID:          newID("risk"),
		Type:        eventType,
		PhoneMasked: phoneMasked,
		IP:          ip,
		DeviceID:    deviceID,
		Scene:       scene,
		Detail:      detail,
		CreatedAt:   now(),
	})
}

func loginLocked(username string, ip string) (bool, string) {
	client, err := repository.Redis()
	if err != nil {
		return false, ""
	}
	ctx := context.Background()
	userKey := repository.RedisKey("login:fail:user", username)
	ipKey := repository.RedisKey("login:fail:ip", ip)
	userFails, _ := client.Get(ctx, userKey).Int()
	ipFails, _ := client.Get(ctx, ipKey).Int()
	if userFails >= 5 {
		return true, "账号登录失败次数过多，请 15 分钟后再试"
	}
	if ipFails >= 20 {
		return true, "登录失败次数过多，请 15 分钟后再试"
	}
	return false, ""
}

func recordLoginFailure(username string, ip string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	ctx := context.Background()
	userKey := repository.RedisKey("login:fail:user", username)
	ipKey := repository.RedisKey("login:fail:ip", ip)
	pipe := client.Pipeline()
	pipe.Incr(ctx, userKey)
	pipe.Expire(ctx, userKey, 15*time.Minute)
	pipe.Incr(ctx, ipKey)
	pipe.Expire(ctx, ipKey, 15*time.Minute)
	_, _ = pipe.Exec(ctx)
}

func clearLoginFailure(username string, ip string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	ctx := context.Background()
	_ = client.Del(ctx, repository.RedisKey("login:fail:user", username), repository.RedisKey("login:fail:ip", ip)).Err()
}

func smsCodeHash(scene model.VerificationScene, phone string, code string) string {
	code = normalizeSmsCode(code)
	mac := hmac.New(sha256.New, []byte(config.Cfg.JWTSecret+":sms-code-v1"))
	_, _ = mac.Write([]byte(fmt.Sprintf("%s:%s:%s", scene, phone, code)))
	return hex.EncodeToString(mac.Sum(nil))
}

func randomNumericCode(length int) (string, error) {
	var code strings.Builder
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		code.WriteByte(byte('0' + n.Int64()))
	}
	return code.String(), nil
}

func inStringList(items []string, value string) bool {
	for _, item := range items {
		if strings.TrimSpace(item) == value {
			return true
		}
	}
	return false
}
