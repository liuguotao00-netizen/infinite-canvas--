package application

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"strings"
	"time"

	authdto "mfncanvas/internal/modules/auth/dto"
	authsvc "mfncanvas/internal/modules/auth/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// ExchangeSmsCodeForTicket 校验短信码并签发短时凭证（大厂「验码换票」）；短信码随即作废。
func ExchangeSmsCodeForTicket(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, code string, deviceID string, codeTTL time.Duration) (ticket string, expiresIn int, err error) {
	phone, err = authsvc.NormalizePhone(phone)
	if err != nil {
		return "", 0, err
	}
	if !authdto.ValidVerificationScene(scene) || scene == verifications.SceneLogin {
		return "", 0, settingssvc.SafeMessageError{Message: "当前场景不支持短信凭证"}
	}
	if err := consumeSmsCodeHash(ctx, redisManager, scene, phone, code); err != nil {
		return "", 0, err
	}
	ttl := authsvc.SmsTicketTTL(codeTTL)
	ticket = kernel.PrefixedID("smstkt")
	record := authsvc.SmsTicketRecord{
		Scene:      string(scene),
		Phone:      phone,
		DeviceID:   strings.TrimSpace(deviceID),
		TicketHash: authsvc.SmsTicketRecordHash(ticket),
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return "", 0, err
	}
	client, err := redisManager.Client()
	if err != nil {
		return "", 0, err
	}
	ctx, cancel := boundedApplicationContext(ctx)
	defer cancel()
	indexKey := authsvc.SmsPhoneTicketIndexKey(scene, phone)
	if old, err := client.Get(ctx, indexKey).Result(); err == nil && old != "" {
		_ = client.Del(ctx, authsvc.SmsTicketKey(old)).Err()
	}
	pipe := client.Pipeline()
	pipe.Set(ctx, authsvc.SmsTicketKey(ticket), raw, ttl)
	pipe.Set(ctx, indexKey, ticket, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return "", 0, err
	}
	return ticket, int(ttl.Seconds()), nil
}

// RequireSmsTicket 校验凭证与手机号、场景、设备一致（不消耗，可重复提交直至业务成功）。
// DeviceID 在签发票据时已记录则请求必须提供且严格相等；未记录则放行缺失设备信息。
func RequireSmsTicket(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, ticket string, deviceID string) error {
	phone, err := authsvc.NormalizePhone(phone)
	if err != nil {
		return err
	}
	record, ticketHash, err := loadSmsTicket(ctx, redisManager, ticket)
	if err != nil {
		return err
	}
	if record.Scene != string(scene) || record.Phone != phone {
		return settingssvc.SafeMessageError{Message: "短信验证已失效，请重新验证"}
	}
	if subtle.ConstantTimeCompare([]byte(record.TicketHash), []byte(ticketHash)) != 1 {
		return settingssvc.SafeMessageError{Message: "短信验证已失效，请重新验证"}
	}
	requestDeviceID := strings.TrimSpace(deviceID)
	if record.DeviceID != "" && (requestDeviceID == "" || record.DeviceID != requestDeviceID) {
		return settingssvc.SafeMessageError{Message: "短信验证设备不一致，请重新验证"}
	}
	return nil
}

// ConsumeSmsProofForAction 高风险业务动作的唯一短信证明入口：
// 必须显式提交 smsTicket 或短信 code，不存在按手机号自动命中历史票据的路径；
// 证明在校验后立即原子消费，并发请求只能有一个进入业务写入。
func ConsumeSmsProofForAction(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, code string, ticket string, deviceID string) error {
	phone, err := authsvc.NormalizePhone(phone)
	if err != nil {
		return err
	}
	ticket = strings.TrimSpace(ticket)
	if ticket != "" {
		if err := RequireSmsTicket(ctx, redisManager, scene, phone, ticket, deviceID); err != nil {
			return err
		}
		consumed, err := authsvc.ConsumeSmsTicketContext(ctx, redisManager, scene, phone, ticket)
		if err != nil {
			return err
		}
		if !consumed {
			return settingssvc.SafeMessageError{Message: "短信验证已失效，请重新验证"}
		}
		return nil
	}
	if strings.TrimSpace(code) == "" {
		return settingssvc.SafeMessageError{Message: "请先完成短信验证"}
	}
	return consumeSmsCodeHash(ctx, redisManager, scene, phone, code)
}

func loadSmsTicket(ctx context.Context, redisManager *platformredis.Manager, ticket string) (authsvc.SmsTicketRecord, string, error) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return authsvc.SmsTicketRecord{}, "", settingssvc.SafeMessageError{Message: "短信验证已失效，请重新验证"}
	}
	client, err := redisManager.Client()
	if err != nil {
		return authsvc.SmsTicketRecord{}, "", err
	}
	ctx, cancel := boundedApplicationContext(ctx)
	defer cancel()
	raw, err := client.Get(ctx, authsvc.SmsTicketKey(ticket)).Result()
	if err != nil {
		return authsvc.SmsTicketRecord{}, "", settingssvc.SafeMessageError{Message: "短信验证已过期，请重新获取验证码并验证"}
	}
	var record authsvc.SmsTicketRecord
	if json.Unmarshal([]byte(raw), &record) != nil {
		return authsvc.SmsTicketRecord{}, "", settingssvc.SafeMessageError{Message: "短信验证已失效，请重新验证"}
	}
	return record, authsvc.SmsTicketRecordHash(ticket), nil
}

var consumeSmsCodeScript = `
local hash = redis.call("HGET", KEYS[1], ARGV[2])
if not hash then
	return 0
end
local attempts = tonumber(redis.call("HGET", KEYS[1], ARGV[3]) or "0")
if attempts >= 5 then
	redis.call("DEL", KEYS[1])
	return 999
end
if hash == ARGV[1] then
	redis.call("DEL", KEYS[1])
	return 100
end
attempts = attempts + 1
if attempts >= 5 then
	redis.call("DEL", KEYS[1])
	return 999
end
redis.call("HSET", KEYS[1], ARGV[3], attempts)
return attempts
`

// consumeSmsCodeHash 原子校验并删除短信码（用于换票或短信登录），并统一失败计数。
func consumeSmsCodeHash(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, code string) error {
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	ctx, cancel := boundedApplicationContext(ctx)
	defer cancel()
	key := authsvc.SmsCodeRedisKey(scene, phone)
	code = authsvc.NormalizeSmsCode(code)
	if code == "" {
		return settingssvc.SafeMessageError{Message: "请输入短信验证码"}
	}
	result, err := client.Eval(ctx, consumeSmsCodeScript, []string{key},
		authsvc.SmsCodeHash(scene, phone, code),
		authsvc.SmsFieldHash,
		authsvc.SmsFieldAttempts,
	).Int64()
	if err != nil {
		return err
	}
	switch {
	case result == 100:
		return nil
	case result == 0:
		return settingssvc.SafeMessageError{Message: "验证码已过期，请重新获取"}
	case result == 999:
		return settingssvc.SafeMessageError{Message: "验证码错误次数过多，请重新获取"}
	default:
		return smsWrongCodeMessage(int(result))
	}
}
