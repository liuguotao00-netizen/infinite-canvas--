package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"

	authhandler "mfncanvas/internal/modules/auth/handler"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"
)

func TestRoutesHighRiskEndpointsTrigger429RateLimit(t *testing.T) {
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-router-rl"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix
	})
	redisManager := platformredis.NewManager()
	t.Cleanup(func() { _ = redisManager.Close() })

	authUser := usersdto.AuthUser{ID: "user-rl-1", Username: "tester", Role: usersdto.UserRoleUser}
	engine := New(Deps{
		Redis: redisManager,
		CurrentUser: func(_ context.Context, token string) (usersdto.AuthUser, bool) {
			if token == "valid-token" {
				return authUser, true
			}
			return usersdto.AuthUser{}, false
		},
		Auth: authhandler.Endpoints{},
	})

	// 1. 公开认证入口按 IP 限流（/api/auth/login 每分钟 20 次，第 21 次必须返回 429 + Retry-After + reason=rate_limited）。
	var got429 bool
	for i := 0; i < 25; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://canvas.example.com/api/auth/login", strings.NewReader(`{}`))
		req.Host = "canvas.example.com"
		req.RemoteAddr = "198.51.100.55:44321"
		req.Header.Set("Origin", "http://canvas.example.com")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			retryAfter, err := strconv.Atoi(rec.Header().Get("Retry-After"))
			if err != nil || retryAfter < 1 {
				t.Fatalf("login 429 missing valid Retry-After header: %q", rec.Header().Get("Retry-After"))
			}
			var env struct {
				Code   int    `json:"code"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("unmarshal 429 body: %v", err)
			}
			if env.Code != 1 || env.Reason != string(kernel.ReasonRateLimited) {
				t.Fatalf("unexpected 429 envelope: %+v", env)
			}
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected /api/auth/login to trigger 429 rate limit")
	}

	// 2. 认证后按 User 维度限流（/api/redeem 每分钟 10 次，第 11 次触发 429）。
	got429 = false
	for i := 0; i < 15; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://canvas.example.com/api/redeem", strings.NewReader(`{}`))
		req.Host = "canvas.example.com"
		req.RemoteAddr = "198.51.100.56:44321"
		req.Header.Set("Authorization", "Bearer valid-token")
		req.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			var env struct {
				Reason string `json:"reason"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &env)
			if env.Reason != string(kernel.ReasonRateLimited) {
				t.Fatalf("redeem 429 reason = %q, want %q", env.Reason, kernel.ReasonRateLimited)
			}
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected /api/redeem to trigger 429 rate limit")
	}
}

func TestRoutesHigh14RateLimitCoverageAndMetricsCounter(t *testing.T) {
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-router-rl-h14"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix
	})
	redisManager := platformredis.NewManager()
	t.Cleanup(func() { _ = redisManager.Close() })

	metrics := observability.NewMetrics()
	authUser := usersdto.AuthUser{ID: "user-rl-h14", Username: "tester", Role: usersdto.UserRoleUser}
	engine := New(Deps{
		Redis:   redisManager,
		Metrics: metrics,
		CurrentUser: func(_ context.Context, token string) (usersdto.AuthUser, bool) {
			if token == "valid-token" {
				return authUser, true
			}
			return usersdto.AuthUser{}, false
		},
		RequireWritable: func(string) error { return nil },
		Auth:            authhandler.Endpoints{},
	})

	cases := []struct {
		name     string
		path     string
		attempts int
		wantRule string
	}{
		{name: "password_setup", path: "/api/auth/password/setup", attempts: 15, wantRule: "auth_password_setup"},
		{name: "runninghub_inspect", path: "/api/v1/workflow-providers/runninghub/inspect", attempts: 25, wantRule: "workflow_inspect"},
		{name: "workflows_agent_draft", path: "/api/v1/workflows/agent-draft", attempts: 65, wantRule: "ai_task_create"},
		{name: "client_diagnostic_report", path: "/api/v1/diagnostics/client-reports", attempts: 8, wantRule: "client_diagnostic_report"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hit429 bool
			for i := 0; i < tc.attempts; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "http://canvas.example.com"+tc.path, strings.NewReader(`{}`))
				req.Host = "canvas.example.com"
				req.RemoteAddr = "198.51.100.77:44321"
				req.Header.Set("Authorization", "Bearer valid-token")
				req.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(rec, req)
				if rec.Code == http.StatusTooManyRequests {
					hit429 = true
					break
				}
			}
			if !hit429 {
				t.Fatalf("expected %s to trigger 429 within %d requests", tc.path, tc.attempts)
			}
			if got := metrics.SampleValue("mfncanvas_http_rate_limited_total", map[string]string{"rule": tc.wantRule}); got < 1 {
				t.Fatalf("mfncanvas_http_rate_limited_total{rule=%q} = %v, want >= 1", tc.wantRule, got)
			}
		})
	}
}

func TestRoutesBridgeAndMCPRateLimits(t *testing.T) {
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-router-rl-bridge"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix
	})
	redisManager := platformredis.NewManager()
	t.Cleanup(func() { _ = redisManager.Close() })

	metrics := observability.NewMetrics()
	authUser := usersdto.AuthUser{ID: "user-rl-bridge", Username: "tester", Role: usersdto.UserRoleUser}
	engine := New(Deps{
		Redis:   redisManager,
		Metrics: metrics,
		CurrentUser: func(_ context.Context, token string) (usersdto.AuthUser, bool) {
			if token == "valid-token" {
				return authUser, true
			}
			return usersdto.AuthUser{}, false
		},
		RequireWritable: func(string) error { return nil },
	})

	cases := []struct {
		name     string
		method   string
		path     string
		token    string
		attempts int
		wantRule string
	}{
		{name: "bridge_pairing_create", method: http.MethodPost, path: "/api/bridge/device-authorizations", token: "", attempts: 15, wantRule: "bridge_pairing_create"},
		{name: "bridge_pairing_poll", method: http.MethodPost, path: "/api/bridge/device-authorizations/token", token: "", attempts: 35, wantRule: "bridge_pairing_poll_refresh"},
		{name: "bridge_pairing_code_shared", method: http.MethodGet, path: "/api/bridge/device-authorizations/preview?code=ABCD-EFGH", token: "valid-token", attempts: 15, wantRule: "bridge_pairing_code"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hit429 bool
			for i := 0; i < tc.attempts; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(tc.method, "http://canvas.example.com"+tc.path, strings.NewReader(`{}`))
				req.Host = "canvas.example.com"
				req.RemoteAddr = "198.51.100.88:44321"
				if tc.token != "" {
					req.Header.Set("Authorization", "Bearer "+tc.token)
				}
				req.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(rec, req)
				if rec.Code == http.StatusTooManyRequests {
					hit429 = true
					break
				}
			}
			if !hit429 {
				t.Fatalf("expected %s %s to trigger 429 within %d requests", tc.method, tc.path, tc.attempts)
			}
			if got := metrics.SampleValue("mfncanvas_http_rate_limited_total", map[string]string{"rule": tc.wantRule}); got < 1 {
				t.Fatalf("mfncanvas_http_rate_limited_total{rule=%q} = %v, want >= 1", tc.wantRule, got)
			}
		})
	}

	// 验证 preview 与 approve 共用同一个 bridge_pairing_code 限流桶（前面 preview 已耗尽该 User+IP 额度，立刻调 approve 也必须 429）
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://canvas.example.com/api/bridge/device-authorizations/approve", strings.NewReader(`{}`))
	req.Host = "canvas.example.com"
	req.RemoteAddr = "198.51.100.88:44321"
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected approve to share bridge_pairing_code bucket with preview and return 429, got %d body=%s", rec.Code, rec.Body.String())
	}
}
