package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const defaultSmsTicketTTL = 15 * time.Minute

type smsTicketRecord struct {
	Scene    string `json:"scene"`
	Phone    string `json:"phone"`
	DeviceID string `json:"deviceId"`
}

func smsTicketKey(ticket string) string {
	return repository.RedisKey("sms:ticket", ticket)
}

func smsPhoneTicketIndexKey(scene model.VerificationScene, phone string) string {
	return repository.RedisKey("sms:phone_ticket", string(scene), phone)
}

func smsTicketTTL(codeTTL time.Duration) time.Duration {
	if codeTTL > defaultSmsTicketTTL {
		return codeTTL
	}
	return defaultSmsTicketTTL
}

func revokeSmsTicketsForPhone(scene model.VerificationScene, phone string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	ctx := context.Background()
	indexKey := smsPhoneTicketIndexKey(scene, phone)
	ticket, err := client.Get(ctx, indexKey).Result()
	if err == nil && ticket != "" {
		_ = client.Del(ctx, smsTicketKey(ticket)).Err()
	}
	_ = client.Del(ctx, indexKey).Err()
}

// ExchangeSmsCodeForTicket 校验短信码并签发短时凭证（大厂「验码换票」）；短信码随即作废。
func ExchangeSmsCodeForTicket(scene model.VerificationScene, phone string, code string, deviceID string, codeTTL time.Duration) (ticket string, expiresIn int, err error) {
	phone, err = NormalizePhone(phone)
	if err != nil {
		return "", 0, err
	}
	if !model.ValidVerificationScene(scene) || scene == model.SceneLogin {
		return "", 0, safeMessageError{message: "当前场景不支持短信凭证"}
	}
	if err := consumeSmsCodeHash(scene, phone, code); err != nil {
		return "", 0, err
	}
	ttl := smsTicketTTL(codeTTL)
	ticket = newID("smstkt")
	record := smsTicketRecord{Scene: string(scene), Phone: phone, DeviceID: strings.TrimSpace(deviceID)}
	raw, _ := json.Marshal(record)
	client, err := repository.Redis()
	if err != nil {
		return "", 0, err
	}
	ctx := context.Background()
	indexKey := smsPhoneTicketIndexKey(scene, phone)
	if old, err := client.Get(ctx, indexKey).Result(); err == nil && old != "" {
		_ = client.Del(ctx, smsTicketKey(old)).Err()
	}
	pipe := client.Pipeline()
	pipe.Set(ctx, smsTicketKey(ticket), raw, ttl)
	pipe.Set(ctx, indexKey, ticket, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return "", 0, err
	}
	return ticket, int(ttl.Seconds()), nil
}

// RequireSmsTicket 校验凭证与手机号、场景一致（不消耗，可重复提交直至业务成功）。
func RequireSmsTicket(scene model.VerificationScene, phone string, ticket string, deviceID string) error {
	phone, err := NormalizePhone(phone)
	if err != nil {
		return err
	}
	record, err := loadSmsTicket(ticket)
	if err != nil {
		return err
	}
	if record.Scene != string(scene) || record.Phone != phone {
		return safeMessageError{message: "短信验证已失效，请重新验证"}
	}
	if record.DeviceID != "" && strings.TrimSpace(deviceID) != "" && record.DeviceID != strings.TrimSpace(deviceID) {
		return safeMessageError{message: "短信验证设备不一致，请重新验证"}
	}
	return nil
}

// ResolveSmsProof 多步业务：优先使用客户端票据，否则沿用同设备已签发票据，否则用短信码换票。
func ResolveSmsProof(scene model.VerificationScene, phone string, code string, ticket string, deviceID string, codeTTL time.Duration) (activeTicket string, err error) {
	phone, err = NormalizePhone(phone)
	if err != nil {
		return "", err
	}
	if ticket != "" {
		if err := RequireSmsTicket(scene, phone, ticket, deviceID); err != nil {
			return "", err
		}
		return ticket, nil
	}
	if indexed, ok := lookupIndexedSmsTicket(scene, phone, deviceID); ok {
		return indexed, nil
	}
	if strings.TrimSpace(code) == "" {
		return "", safeMessageError{message: "请先完成短信验证"}
	}
	activeTicket, _, err = ExchangeSmsCodeForTicket(scene, phone, code, deviceID, codeTTL)
	return activeTicket, err
}

func lookupIndexedSmsTicket(scene model.VerificationScene, phone string, deviceID string) (string, bool) {
	client, err := repository.Redis()
	if err != nil {
		return "", false
	}
	ctx := context.Background()
	ticket, err := client.Get(ctx, smsPhoneTicketIndexKey(scene, phone)).Result()
	if err != nil || ticket == "" {
		return "", false
	}
	record, err := loadSmsTicket(ticket)
	if err != nil {
		return "", false
	}
	if record.Scene != string(scene) || record.Phone != phone {
		return "", false
	}
	if record.DeviceID != "" && strings.TrimSpace(deviceID) != "" && record.DeviceID != strings.TrimSpace(deviceID) {
		return "", false
	}
	return ticket, true
}

func loadSmsTicket(ticket string) (smsTicketRecord, error) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return smsTicketRecord{}, safeMessageError{message: "短信验证已失效，请重新验证"}
	}
	client, err := repository.Redis()
	if err != nil {
		return smsTicketRecord{}, err
	}
	raw, err := client.Get(context.Background(), smsTicketKey(ticket)).Result()
	if err != nil {
		return smsTicketRecord{}, safeMessageError{message: "短信验证已过期，请重新获取验证码并验证"}
	}
	var record smsTicketRecord
	if json.Unmarshal([]byte(raw), &record) != nil {
		return smsTicketRecord{}, safeMessageError{message: "短信验证已失效，请重新验证"}
	}
	return record, nil
}

// ConsumeSmsTicket 业务成功后作废凭证。
func ConsumeSmsTicket(scene model.VerificationScene, phone string, ticket string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	ctx := context.Background()
	_ = client.Del(ctx, smsTicketKey(ticket)).Err()
	_ = client.Del(ctx, smsPhoneTicketIndexKey(scene, phone)).Err()
}

// consumeSmsCodeHash 校验并删除短信码（用于换票或短信登录）。
func consumeSmsCodeHash(scene model.VerificationScene, phone string, code string) error {
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	ctx := context.Background()
	key := smsCodeRedisKey(scene, phone)
	code = normalizeSmsCode(code)
	if code == "" {
		return safeMessageError{message: "请输入短信验证码"}
	}
	hash, err := client.HGet(ctx, key, smsFieldHash).Result()
	if smsCodeKeyMissing(err) {
		return safeMessageError{message: "验证码已过期，请重新获取"}
	}
	if err != nil {
		return err
	}
	attempts, _ := client.HGet(ctx, key, smsFieldAttempts).Int()
	if smsTooManyAttempts(attempts) {
		_ = client.Del(ctx, key).Err()
		return safeMessageError{message: "验证码错误次数过多，请重新获取"}
	}
	if hash != smsCodeHash(scene, phone, code) {
		attempts++
		_ = client.HSet(ctx, key, smsFieldAttempts, attempts).Err()
		if smsTooManyAttempts(attempts) {
			_ = client.Del(ctx, key).Err()
			return safeMessageError{message: "验证码错误次数过多，请重新获取"}
		}
		return smsWrongCodeMessage(attempts)
	}
	_ = client.Del(ctx, key).Err()
	return nil
}
