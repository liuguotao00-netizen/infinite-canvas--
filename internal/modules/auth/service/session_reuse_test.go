package service

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func TestRefreshReuseTokenIsSingleUse(t *testing.T) {
	server := miniredis.RunT(t)
	previousAddr := config.Cfg.RedisAddr
	previousPrefix := config.Cfg.RedisPrefix
	config.Cfg.RedisAddr = server.Addr()
	config.Cfg.RedisPrefix = "test-auth"
	t.Cleanup(func() {
		config.Cfg.RedisAddr = previousAddr
		config.Cfg.RedisPrefix = previousPrefix
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })

	// 旧 refresh token 重放检测：标记一次后只能弹出一次并触发会话吊销。
	MarkRefreshReuseContext(context.Background(), manager, "old-hash", "session-1")
	if got := PopReuseSessionContext(context.Background(), manager, "old-hash"); got != "session-1" {
		t.Fatalf("PopReuseSessionContext = %q, want session-1", got)
	}
	if got := PopReuseSessionContext(context.Background(), manager, "old-hash"); got != "" {
		t.Fatalf("reuse marker must be single-use, got %q", got)
	}
}
