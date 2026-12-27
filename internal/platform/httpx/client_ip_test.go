package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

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
	// 遇到非法条目必须 fail-closed 停止向左追溯，绝不能跳过垃圾项采信左侧客户端伪造 IP。
	if got := ClientIP("10.0.0.2:1234", "198.51.100.9, garbage, 10.0.0.7"); got != "10.0.0.7" {
		t.Fatalf("invalid hop in XFF must stop traversal fail-closed, got %q", got)
	}
	if got := ClientIP("203.0.113.10:1234", "198.51.100.9, 10.0.0.7"); got != "203.0.113.10" {
		t.Fatalf("untrusted direct peer must ignore spoofed chain, got %q", got)
	}
}

func TestClientIPFromRequestMatchesGinTrustedProxies(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	gin.SetMode(gin.TestMode)

	t.Run("多条 X-Forwarded-For 头合并按右到左解析，防止多头欺骗", func(t *testing.T) {
		config.Cfg.TrustedProxies = "10.0.0.0/8"
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.0.0.2:5555"
		// 客户端先伪造第一条头，可信代理通过 Add 追加真实来源作为第二条头。
		req.Header.Add("X-Forwarded-For", "1.2.3.4")
		req.Header.Add("X-Forwarded-For", "198.51.100.42")
		if got := ClientIPFromRequest(req); got != "198.51.100.42" {
			t.Fatalf("multi-header XFF must use rightmost untrusted hop, got %q", got)
		}
	})

	t.Run("可信代理支持 X-Real-IP 与 IPv4-mapped IPv6，并与 Gin SetTrustedProxies 保持一致", func(t *testing.T) {
		config.Cfg.TrustedProxies = "10.0.0.0/8"
		engine := gin.New()
		if err := engine.SetTrustedProxies(config.TrustedProxyList()); err != nil {
			t.Fatal(err)
		}
		var ginIP, httpxIP string
		engine.GET("/ip", func(c *gin.Context) {
			ginIP = c.ClientIP()
			httpxIP = ClientIPFromRequest(c.Request)
			c.Status(http.StatusOK)
		})

		cases := []struct {
			name       string
			remoteAddr string
			xff        string
			xRealIP    string
			want       string
		}{
			{"trusted_xff", "10.0.0.2:1234", "198.51.100.9, 10.0.0.8", "", "198.51.100.9"},
			{"trusted_real_ip", "10.0.0.2:1234", "", "198.51.100.11", "198.51.100.11"},
			{"untrusted_real_ip_ignored", "203.0.113.5:1234", "", "198.51.100.11", "203.0.113.5"},
			{"trusted_ipv4_mapped_remote", "[::ffff:10.0.0.2]:1234", "198.51.100.12", "", "198.51.100.12"},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(http.MethodGet, "/ip", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.xRealIP != "" {
				req.Header.Set("X-Real-IP", tc.xRealIP)
			}
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			if httpxIP != tc.want {
				t.Fatalf("%s: httpxIP=%q want %q", tc.name, httpxIP, tc.want)
			}
			if tc.name != "trusted_ipv4_mapped_remote" && ginIP != httpxIP {
				t.Fatalf("%s: ginIP=%q != httpxIP=%q", tc.name, ginIP, httpxIP)
			}
		}
	})
}
