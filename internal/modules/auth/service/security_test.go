package service

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func boolRef(v bool) *bool { return &v }

func TestLoginLockedWithOptionsFailClosedAndOpen(t *testing.T) {
	ctx := context.Background()

	// 1. Redis 未配置（nil）：显式 fail-open 放行，显式 fail-closed 拒登。
	if locked, _ := LoginLockedWithOptions(ctx, nil, "alice", "1.1.1.1", LoginLockOptions{FailClosed: boolRef(false)}); locked {
		t.Fatal("nil redis with fail-open must not lock")
	}
	if locked, msg := LoginLockedWithOptions(ctx, nil, "alice", "1.1.1.1", LoginLockOptions{FailClosed: boolRef(true)}); !locked || msg == "" {
		t.Fatalf("nil redis with fail-closed must lock, got locked=%v msg=%q", locked, msg)
	}

	// 2. 运行期 Redis 断连故障：fail-closed 拒登，fail-open 放行。
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-login-lock"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })
	if _, err := manager.Client(); err != nil {
		t.Fatal(err)
	}
	server.Close()

	if locked, msg := LoginLockedWithOptions(ctx, manager, "alice", "1.1.1.1", LoginLockOptions{FailClosed: boolRef(true)}); !locked || msg == "" {
		t.Fatalf("redis outage with fail-closed must lock, got locked=%v msg=%q", locked, msg)
	}
	if locked, _ := LoginLockedWithOptions(ctx, manager, "alice", "1.1.1.1", LoginLockOptions{FailClosed: boolRef(false)}); locked {
		t.Fatal("redis outage with fail-open must not lock")
	}
	_ = manager.Close()
}

func TestValidateAccountNameRejectsMainlandPhoneFormat(t *testing.T) {
	if _, err := ValidateAccountName("13800138000"); err == nil {
		t.Fatal("11-digit mainland phone format must be rejected as account name")
	}
	if _, err := ValidateAccountName(""); err == nil || err.Error() != "登录账号不能为空" {
		t.Fatalf("unexpected empty error: %v", err)
	}
	if got, err := ValidateAccountName("alice_01"); err != nil || got != "alice_01" {
		t.Fatalf("valid account name failed: got=%q err=%v", got, err)
	}
}
