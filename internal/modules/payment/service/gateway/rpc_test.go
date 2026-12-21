package payment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"
)

// scriptProvider 用真实可执行脚本模拟 yingce.payment/v1 RPC 进程。
func scriptProvider(t *testing.T, script string) *RPCProvider {
	t.Helper()
	dir := t.TempDir()
	command := filepath.Join(dir, "provider")
	if err := os.WriteFile(command, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	provider, err := NewExecRPCProvider(Descriptor{ID: "test-provider", PluginID: "test-plugin", PluginVersion: "1.0.0"}, command)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestRPCProviderConcurrentCallsAreRaceFree(t *testing.T) {
	provider := scriptProvider(t, "cat >/dev/null\nprintf '%s\\n' '{\"ok\":true}'")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if err := provider.ValidateConfig(Config{"appId": "a"}); err != nil {
					t.Errorf("concurrent call failed: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestRPCProviderReadsLargeStderrConcurrently(t *testing.T) {
	provider := scriptProvider(t, `cat >/dev/null
i=0
while [ $i -lt 1200 ]; do
  printf '%0100d' 0 >&2
  i=$((i+1))
done
printf '%s\n' '{"ok":true}'`)
	if err := provider.ValidateConfig(Config{}); err != nil {
		t.Fatalf("large stderr should not deadlock: %v", err)
	}
}

func TestRPCProviderTimeoutKillsProcess(t *testing.T) {
	provider := scriptProvider(t, "sleep 2\nprintf '%s\\n' '{\"ok\":true}'")
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := provider.QueryOrder(ctx, Config{}, QueryRequest{MerchantOrderNo: "m1"})
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "plugin_timeout" {
		t.Fatalf("timeout error = %#v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
}

func TestRPCProviderRejectsOversizedOutput(t *testing.T) {
	provider := scriptProvider(t, `cat >/dev/null
head -c 2100000 /dev/zero | tr '\0' 'x'
printf '\n'`)
	err := provider.ValidateConfig(Config{})
	if err == nil || !strings.Contains(err.Error(), "超过安全限制") {
		t.Fatalf("oversized output error = %v", err)
	}
}

func TestEnsurePluginBinaryRejectsInvalidNameAndProductionBuild(t *testing.T) {
	if _, err := ResolvePluginCommand("Bad_Name!"); err == nil {
		t.Fatal("invalid plugin name must be rejected before env/build")
	}
	if _, err := resolvePluginCommand("../evil"); err == nil {
		t.Fatal("path traversal plugin name must be rejected")
	}
	previous := config.Cfg.PaymentPluginDevBuild
	config.Cfg.PaymentPluginDevBuild = false
	t.Cleanup(func() { config.Cfg.PaymentPluginDevBuild = previous })
	if _, err := ensurePluginBinary("alipay-page"); err == nil || !strings.Contains(err.Error(), "禁止运行时构建") {
		t.Fatalf("default build denial error = %v", err)
	}
	t.Setenv("APP_ENV", "production")
	config.Cfg.PaymentPluginDevBuild = true
	if _, err := ensurePluginBinary("alipay-page"); err == nil || !strings.Contains(err.Error(), "禁止运行时构建") {
		t.Fatalf("production build denial error = %v", err)
	}
}
