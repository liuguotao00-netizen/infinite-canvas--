package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

func newLimitEnv(t *testing.T) (*miniredis.Miniredis, *platformredis.Manager) {
	t.Helper()
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-sms"
	t.Cleanup(func() { config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix })
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })
	return server, manager
}

var testLimits = SmsLimits{Interval: time.Minute, PhoneHour: 5, PhoneDay: 10, IPHour: 10, IPDay: 30, GlobalDay: 3000}

// 冷却抢占原子：并发同手机号同场景只有一个请求成功。
func TestReserveSmsSendCooldownIsAtomic(t *testing.T) {
	_, manager := newLimitEnv(t)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13800000000", "1.1.1.1", testLimits, time.Now())
			if err == nil && violation == SmsLimitNone {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("successful reservations = %d, want 1", ok.Load())
	}
}

// 分桶 + 仅首次设置 TTL：后续发送不顺延 TTL；跨小时进入新桶，旧桶配额不影响新桶。
func TestReserveSmsSendBucketsDoNotExtendTTL(t *testing.T) {
	server, manager := newLimitEnv(t)
	limits := testLimits
	limits.Interval = time.Second
	limits.PhoneHour = 2
	start := time.Date(2026, 12, 23, 10, 5, 0, 0, time.Local)
	reserve := func(now time.Time) SmsLimitViolation {
		_, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13800000000", "1.1.1.1", limits, now)
		if err != nil {
			t.Fatal(err)
		}
		return violation
	}
	hourKey := platformredis.Key("sms:limit:phone", "13800000000", "hour", start.Format("2006010215"))
	globalKey := platformredis.Key("sms:limit:global", "day", start.Format("20060102"))
	if reserve(start) != SmsLimitNone {
		t.Fatal("first reserve must pass")
	}
	firstTTL := server.TTL(hourKey)
	server.FastForward(30 * time.Minute)
	if reserve(start.Add(30*time.Minute)) != SmsLimitNone {
		t.Fatal("second reserve must pass")
	}
	if ttl := server.TTL(hourKey); ttl > firstTTL-29*time.Minute {
		t.Fatalf("TTL extended: first=%v now=%v", firstTTL, ttl)
	}
	if ttl := server.TTL(globalKey); ttl > 25*time.Hour-29*time.Minute {
		t.Fatalf("global TTL extended: %v", ttl)
	}
	server.FastForward(2 * time.Second)
	if got := reserve(start.Add(31 * time.Minute)); got != SmsLimitPhoneHour {
		t.Fatalf("third reserve in same hour = %v, want phone hour limit", got)
	}
	if got := reserve(start.Add(time.Hour)); got != SmsLimitNone {
		t.Fatalf("next hour bucket = %v, want pass", got)
	}
}

// 失败回滚：Release 归还冷却与配额。
func TestSmsReservationReleaseRestoresQuota(t *testing.T) {
	_, manager := newLimitEnv(t)
	limits := testLimits
	limits.PhoneHour = 1
	now := time.Now()
	reservation, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13800000000", "1.1.1.1", limits, now)
	if err != nil || violation != SmsLimitNone {
		t.Fatalf("reserve: %v %v", violation, err)
	}
	reservation.Release(context.Background())
	if _, violation, err = ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13800000000", "1.1.1.1", limits, now); err != nil || violation != SmsLimitNone {
		t.Fatalf("reserve after release: %v %v", violation, err)
	}
}

// 登录成功只清用户维度失败计数，IP 维度必须保留。
func TestClearLoginFailureKeepsIPCounter(t *testing.T) {
	server, manager := newLimitEnv(t)
	RecordLoginFailureContext(context.Background(), manager, "alice", "9.9.9.9")
	ClearLoginFailureContext(context.Background(), manager, "alice")
	if server.Exists(platformredis.Key("login:fail:user", "alice")) {
		t.Fatal("user counter must be cleared")
	}
	if !server.Exists(platformredis.Key("login:fail:ip", "9.9.9.9")) {
		t.Fatal("ip counter must not be cleared")
	}
}

// TestSmsReleaseNeverLeavesNegativeKey 验证 SMS 限流释放使用原子 Lua 脚本：
// 1) 计数键已过期时 Release 不创建永不过期的 -1 键；
// 2) 计数为 1 时 Release 直接 DEL（重复 Release 仍不产生 -1）；
// 3) 计数 > 1 时 Release DECR 并保留正 TTL；
// 4) 慢请求在冷却过期后被新请求抢占，旧请求的 Release 不会误删新请求的冷却键。
func TestSmsReleaseNeverLeavesNegativeKey(t *testing.T) {
	server, manager := newLimitEnv(t)
	limits := testLimits
	limits.Interval = 30 * time.Second
	limits.PhoneHour = 5
	start := time.Date(2026, 12, 23, 14, 0, 0, 0, time.Local)

	// 场景 1：单次抢占后所有桶键过期，再调 Release 不得残留任何键或 -1。
	resExpired, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13900000001", "2.2.2.1", limits, start)
	if err != nil || violation != SmsLimitNone {
		t.Fatalf("reserve 1: violation=%v err=%v", violation, err)
	}
	server.FastForward(26 * time.Hour)
	resExpired.Release(context.Background())
	for _, key := range resExpired.keys {
		if server.Exists(key) {
			val, _ := server.Get(key)
			t.Fatalf("expired key %s must not be recreated by Release, got value=%q", key, val)
		}
	}

	// 场景 2：计数为 1 时 Release 应 DEL，连续两次 Release 仍不留 0/-1 键。
	resOnce, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13900000002", "2.2.2.2", limits, start)
	if err != nil || violation != SmsLimitNone {
		t.Fatalf("reserve 2: violation=%v err=%v", violation, err)
	}
	resOnce.Release(context.Background())
	resOnce.Release(context.Background())
	for _, key := range resOnce.keys {
		if server.Exists(key) {
			val, _ := server.Get(key)
			t.Fatalf("key %s must be deleted when count<=1, got value=%q", key, val)
		}
	}

	// 场景 3：同桶两次抢占（计数=2），冷却过期后第二次抢占成功；释放第一次慢请求时：
	// - 计数从 2 降为 1 且仍保有正 TTL；
	// - 第二次抢占的新冷却键不被第一次慢请求的 Release 误删！
	resSlowA, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13900000003", "2.2.2.3", limits, start)
	if err != nil || violation != SmsLimitNone {
		t.Fatalf("reserve A: violation=%v err=%v", violation, err)
	}
	server.FastForward(31 * time.Second)
	resNewB, violation, err := ReserveSmsSend(context.Background(), manager, verifications.SceneLogin, "13900000003", "2.2.2.3", limits, start.Add(31*time.Second))
	if err != nil || violation != SmsLimitNone {
		t.Fatalf("reserve B: violation=%v err=%v", violation, err)
	}
	resSlowA.Release(context.Background())
	if !server.Exists(resNewB.keys[0]) {
		t.Fatal("stale release from request A must not delete cooldown key owned by request B")
	}
	for _, key := range resNewB.keys[1:] {
		val, getErr := server.Get(key)
		if getErr != nil || val != "1" {
			t.Fatalf("counter %s after decrementing from 2 = %q err=%v, want 1", key, val, getErr)
		}
		if ttl := server.TTL(key); ttl <= 0 {
			t.Fatalf("counter %s must keep positive TTL, got %v", key, ttl)
		}
	}
}
