package httpx

import (
	"testing"

	"mfncanvas/internal/platform/config"
)

// ClientIP 只允许从显式配置的可信代理链读取转发头，防止客户端伪造 X-Forwarded-For 影响限流与审计。
func TestClientIPOnlyTrustsConfiguredProxy(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.TrustedProxies = ""

	if got := ClientIP("203.0.113.10:1234", "198.51.100.9"); got != "203.0.113.10" {
		t.Fatalf("untrusted forwarded header must be ignored, got %q", got)
	}
	config.Cfg.TrustedProxies = "10.0.0.0/8, 192.168.1.10"
	if got := ClientIP("10.0.0.2:1234", "198.51.100.9, 10.0.0.7"); got != "198.51.100.9" {
		t.Fatalf("trusted proxy chain should resolve first non-proxy client, got %q", got)
	}
	if got := ClientIP("10.0.0.2:1234", "not-an-ip"); got != "10.0.0.2" {
		t.Fatalf("invalid forwarded value must fall back to remote addr, got %q", got)
	}
	if got := ClientIP("203.0.113.10:1234", "198.51.100.9, 10.0.0.7"); got != "203.0.113.10" {
		t.Fatalf("untrusted direct peer must ignore spoofed chain, got %q", got)
	}
}
