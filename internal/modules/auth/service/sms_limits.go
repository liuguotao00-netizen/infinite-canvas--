package service

import (
	"context"
	"time"

	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// SmsLimits 是一次短信发送需要满足的冷却与分桶配额（均已由调用方补齐默认值）。
type SmsLimits struct {
	Interval                                      time.Duration
	PhoneHour, PhoneDay, IPHour, IPDay, GlobalDay int
}

// SmsLimitViolation 表示被哪一项限制拒绝；SmsLimitNone 代表抢占成功。
type SmsLimitViolation int

const (
	SmsLimitNone SmsLimitViolation = iota
	SmsLimitCooldown
	SmsLimitPhoneHour
	SmsLimitPhoneDay
	SmsLimitIPHour
	SmsLimitIPDay
	SmsLimitGlobalDay
)

// smsReserveScript 在单次原子执行中完成「冷却 + 5 个配额」的检查与抢占：
// 任何一项不满足立即返回其序号且不产生副作用；全部满足才 SET 冷却（写入本次唯一令牌）并 INCR 配额。
// 配额 Key 已按自然小时/自然日分桶，仅在首次 INCR（结果为 1）时设置 EXPIRE，TTL 不会被后续发送顺延。
const smsReserveScript = `
if redis.call('EXISTS', KEYS[1]) == 1 then return 1 end
for i = 2, 6 do
  local n = tonumber(redis.call('GET', KEYS[i]) or '0')
  if n >= tonumber(ARGV[i]) then return i end
end
redis.call('SET', KEYS[1], ARGV[9], 'EX', ARGV[1], 'NX')
for i = 2, 6 do
  if redis.call('INCR', KEYS[i]) == 1 then
    if i == 2 or i == 4 then redis.call('EXPIRE', KEYS[i], ARGV[7]) else redis.call('EXPIRE', KEYS[i], ARGV[8]) end
  end
end
return 0
`

// smsReleaseScript 在单次原子执行中安全归还冷却与配额：
// 1. 仅当冷却键仍持有本次抢占令牌时才 DEL，避免慢请求误删后续新请求的冷却键；
// 2. 配额键存在且 > 1 时 DECR（保留原 TTL），<= 1 时 DEL，不存在时跳过，绝不产生永不过期的 -1 残留键。
const smsReleaseScript = `
if ARGV[1] ~= '' and redis.call('GET', KEYS[1]) == ARGV[1] then
  redis.call('DEL', KEYS[1])
end
for i = 2, #KEYS do
  local raw = redis.call('GET', KEYS[i])
  if raw then
    local n = tonumber(raw)
    if not n or n <= 1 then
      redis.call('DEL', KEYS[i])
    else
      redis.call('DECR', KEYS[i])
    end
  end
end
return 1
`

// SmsReservation 是一次成功抢占的凭据；发送链路后续失败时调用 Release 归还冷却与配额。
type SmsReservation struct {
	manager *platformredis.Manager
	keys    []string
	token   string
}

// ReserveSmsSend 是短信频控的唯一入口（application 层只调用它）：原子检查并抢占冷却与配额。
// now 决定自然小时/自然日分桶。返回的 violation 非 SmsLimitNone 时未抢占任何资源。
func ReserveSmsSend(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, ip string, limits SmsLimits, now time.Time) (SmsReservation, SmsLimitViolation, error) {
	client, err := redisManager.Client()
	if err != nil {
		return SmsReservation{}, SmsLimitNone, err
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	hour, day := now.Format("2006010215"), now.Format("20060102")
	keys := []string{
		smsCooldownKey(scene, phone),
		platformredis.Key("sms:limit:phone", phone, "hour", hour),
		platformredis.Key("sms:limit:phone", phone, "day", day),
		platformredis.Key("sms:limit:ip", ip, "hour", hour),
		platformredis.Key("sms:limit:ip", ip, "day", day),
		platformredis.Key("sms:limit:global", "day", day),
	}
	token := kernel.NewID()
	got, err := client.Eval(ctx, smsReserveScript, keys,
		int(limits.Interval.Seconds()), limits.PhoneHour, limits.PhoneDay, limits.IPHour, limits.IPDay, limits.GlobalDay,
		int((2 * time.Hour).Seconds()), int((25 * time.Hour).Seconds()), token).Int()
	if err != nil {
		return SmsReservation{}, SmsLimitNone, err
	}
	if got != 0 {
		return SmsReservation{}, SmsLimitViolation(got), nil
	}
	return SmsReservation{manager: redisManager, keys: keys, token: token}, SmsLimitNone, nil
}

// Release 原子归还一次抢占：按令牌条件删除冷却键，并对存在的配额键安全扣减或清理（>1 则 DECR，<=1 则 DEL）。
func (r SmsReservation) Release(ctx context.Context) {
	if r.manager == nil || len(r.keys) == 0 {
		return
	}
	client, err := r.manager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	_ = client.Eval(ctx, smsReleaseScript, r.keys, r.token).Err()
}
