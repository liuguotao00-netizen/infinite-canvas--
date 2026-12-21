package service

import (
	"context"
	"strings"
	"time"

	verifications "mfncanvas/internal/shared/verifications"

	platformredis "mfncanvas/internal/platform/redis"
)

const defaultSmsTicketTTL = 15 * time.Minute

type SmsTicketRecord struct {
	Scene      string `json:"scene"`
	Phone      string `json:"phone"`
	DeviceID   string `json:"deviceId"`
	TicketHash string `json:"ticketHash"`
}

// SmsTicketKey 只使用票据哈希作为 Redis 键，避免原始凭证落日志或缓存键。
func SmsTicketKey(ticket string) string {
	return platformredis.Key("sms:ticket", HashToken(strings.TrimSpace(ticket)))
}

// SmsTicketRecordHash 返回票据在服务端校验使用的常量时间哈希。
func SmsTicketRecordHash(ticket string) string {
	return HashToken(strings.TrimSpace(ticket))
}

func SmsPhoneTicketIndexKey(scene verifications.VerificationScene, phone string) string {
	return platformredis.Key("sms:phone_ticket", string(scene), phone)
}

func SmsTicketTTL(codeTTL time.Duration) time.Duration {
	if codeTTL > defaultSmsTicketTTL {
		return codeTTL
	}
	return defaultSmsTicketTTL
}

// RevokeSmsTicketsForPhoneContext 沿请求 ctx 撤销手机号既有短信票据。
func RevokeSmsTicketsForPhoneContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string) {
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	indexKey := SmsPhoneTicketIndexKey(scene, phone)
	ticket, err := client.Get(ctx, indexKey).Result()
	if err == nil && ticket != "" {
		_ = client.Del(ctx, SmsTicketKey(ticket)).Err()
	}
	_ = client.Del(ctx, indexKey).Err()
}

var consumeSmsTicketScript = `
local deleted = redis.call("DEL", KEYS[1])
if deleted == 1 then
	local indexed = redis.call("GET", KEYS[2])
	if indexed == ARGV[1] then
		redis.call("DEL", KEYS[2])
	end
end
return deleted
`

// ConsumeSmsTicketContext 原子作废短信凭证；返回是否由本次调用成功消费，防止并发重放。
func ConsumeSmsTicketContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, ticket string) (bool, error) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return false, nil
	}
	client, err := redisManager.Client()
	if err != nil {
		return false, err
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	deleted, err := client.Eval(ctx, consumeSmsTicketScript, []string{
		SmsTicketKey(ticket),
		SmsPhoneTicketIndexKey(scene, phone),
	}, ticket).Int64()
	if err != nil {
		return false, err
	}
	return deleted == 1, nil
}
