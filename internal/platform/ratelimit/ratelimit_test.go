package ratelimit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis_rate/v10"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

type testUserKey struct{}

func newTestRedisManager(t *testing.T) (*miniredis.Miniredis, *platformredis.Manager) {
	t.Helper()
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-rl"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })
	return server, manager
}

func boolPtr(v bool) *bool { return &v }

func TestLimiterNilRedisPassesThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := New(nil, Options{})
	engine := gin.New()
	engine.GET("/ping", limiter.Middleware(RuleAuthCaptcha()), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	for range 5 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("nil redis should pass through, got %d", rec.Code)
		}
	}
}

func TestLimiterIPDimensionTriggers429WithRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, manager := newTestRedisManager(t)
	limiter := New(manager, Options{FailClosed: boolPtr(true)})

	rule := Rule{Name: "test_ip", Dimension: DimensionIP, Limit: redis_rate.PerMinute(2)}
	engine := gin.New()
	engine.GET("/limited", limiter.Middleware(rule), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	perform := func(remoteAddr string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = remoteAddr
		engine.ServeHTTP(rec, req)
		return rec
	}

	if rec := perform("198.51.100.10:12345"); rec.Code != http.StatusOK {
		t.Fatalf("first request status = %d, want 200", rec.Code)
	}
	if rec := perform("198.51.100.10:12346"); rec.Code != http.StatusOK {
		t.Fatalf("second request status = %d, want 200", rec.Code)
	}
	blocked := perform("198.51.100.10:12347")
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("third request status = %d, want 429 body=%s", blocked.Code, blocked.Body.String())
	}
	retryAfter, err := strconv.Atoi(blocked.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 {
		t.Fatalf("Retry-After header invalid: %q", blocked.Header().Get("Retry-After"))
	}
	var env struct {
		Code      int    `json:"code"`
		Reason    string `json:"reason"`
		Retryable bool   `json:"retryable"`
	}
	if err := json.Unmarshal(blocked.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal 429 body: %v", err)
	}
	if env.Code != 1 || env.Reason != string(kernel.ReasonRateLimited) || !env.Retryable {
		t.Fatalf("unexpected 429 envelope: %+v", env)
	}
	// 不同 IP 互不影响。
	if rec := perform("198.51.100.11:12345"); rec.Code != http.StatusOK {
		t.Fatalf("different IP should pass, got %d", rec.Code)
	}
}

func TestLimiterUserDimensionIsolatesUsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, manager := newTestRedisManager(t)
	limiter := New(manager, Options{
		FailClosed: boolPtr(true),
		UserIDFromContext: func(ctx context.Context) string {
			v, _ := ctx.Value(testUserKey{}).(string)
			return v
		},
	})

	rule := Rule{Name: "test_user", Dimension: DimensionUser, Limit: redis_rate.PerMinute(1)}
	engine := gin.New()
	engine.POST("/action",
		func(c *gin.Context) {
			if uid := c.GetHeader("X-Test-User"); uid != "" {
				c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), testUserKey{}, uid))
			}
			c.Next()
		},
		limiter.Middleware(rule),
		func(c *gin.Context) { c.String(http.StatusOK, "ok") },
	)

	send := func(userID string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/action", nil)
		req.RemoteAddr = "198.51.100.20:1000"
		req.Header.Set("X-Test-User", userID)
		engine.ServeHTTP(rec, req)
		return rec
	}

	if rec := send("user-a"); rec.Code != http.StatusOK {
		t.Fatalf("user-a first status = %d", rec.Code)
	}
	if rec := send("user-a"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("user-a second status = %d, want 429", rec.Code)
	}
	// 同 IP 的另一个用户拥有独立桶，不受影响。
	if rec := send("user-b"); rec.Code != http.StatusOK {
		t.Fatalf("user-b first status = %d, want 200", rec.Code)
	}
}

func TestLimiterRedisOutageFailClosedVsFailOpen(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server, manager := newTestRedisManager(t)
	// 先建连再关停 miniredis 模拟运行期 Redis 故障。
	if _, err := manager.Client(); err != nil {
		t.Fatalf("connect miniredis: %v", err)
	}
	server.Close()

	rule := Rule{Name: "outage", Dimension: DimensionIP, Limit: redis_rate.PerMinute(5)}

	closedEngine := gin.New()
	closedEngine.GET("/test", New(manager, Options{FailClosed: boolPtr(true)}).Middleware(rule), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	rec := httptest.NewRecorder()
	closedEngine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("fail-closed outage status = %d, want 503 body=%s", rec.Code, rec.Body.String())
	}

	openEngine := gin.New()
	openEngine.GET("/test", New(manager, Options{FailClosed: boolPtr(false)}).Middleware(rule), func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	recOpen := httptest.NewRecorder()
	openEngine.ServeHTTP(recOpen, httptest.NewRequest(http.MethodGet, "/test", nil))
	if recOpen.Code != http.StatusOK {
		t.Fatalf("fail-open outage status = %d, want 200", recOpen.Code)
	}
}

func TestAuthAccountDeleteRuleReturns429AndSplitsRefreshAndSmsStatusBuckets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, manager := newTestRedisManager(t)
	limiter := New(manager, Options{
		FailClosed: boolPtr(true),
		UserIDFromContext: func(ctx context.Context) string {
			v, _ := ctx.Value(testUserKey{}).(string)
			return v
		},
	})

	engine := gin.New()
	engine.POST("/api/auth/account/delete",
		func(c *gin.Context) {
			if uid := c.GetHeader("X-Test-User"); uid != "" {
				c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), testUserKey{}, uid))
			}
			c.Next()
		},
		limiter.Middleware(RuleAuthAccountDelete()),
		func(c *gin.Context) { c.String(http.StatusOK, "ok") },
	)
	engine.POST("/api/auth/login", limiter.Middleware(RuleAuthPublic()), func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	engine.POST("/api/auth/refresh", limiter.Middleware(RuleAuthRefresh()), func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	engine.GET("/api/auth/sms/status", limiter.Middleware(RuleAuthSmsStatus()), func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	// 1. 注销接口按用户 10/min：前 10 次放行，第 11 次返回 429。
	for i := 1; i <= 10; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/account/delete", nil)
		req.RemoteAddr = "198.51.100.30:1000"
		req.Header.Set("X-Test-User", "u-del-1")
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("delete attempt %d status = %d, want 200", i, rec.Code)
		}
	}
	rec11 := httptest.NewRecorder()
	req11 := httptest.NewRequest(http.MethodPost, "/api/auth/account/delete", nil)
	req11.RemoteAddr = "198.51.100.30:1001"
	req11.Header.Set("X-Test-User", "u-del-1")
	engine.ServeHTTP(rec11, req11)
	if rec11.Code != http.StatusTooManyRequests {
		t.Fatalf("delete attempt 11 status = %d, want 429 body=%s", rec11.Code, rec11.Body.String())
	}

	// 2. 拆桶验证：打满 auth_public (20/min) 后，/auth/refresh 与 /auth/sms/status 仍不受影响。
	for i := 0; i < 20; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		req.RemoteAddr = "198.51.100.40:1000"
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login attempt %d status = %d, want 200", i+1, rec.Code)
		}
	}
	recLogin21 := httptest.NewRecorder()
	reqLogin21 := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	reqLogin21.RemoteAddr = "198.51.100.40:1001"
	engine.ServeHTTP(recLogin21, reqLogin21)
	if recLogin21.Code != http.StatusTooManyRequests {
		t.Fatalf("login attempt 21 status = %d, want 429", recLogin21.Code)
	}
	for _, target := range []struct{ method, path string }{
		{http.MethodPost, "/api/auth/refresh"},
		{http.MethodGet, "/api/auth/sms/status"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(target.method, target.path, nil)
		req.RemoteAddr = "198.51.100.40:1002"
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s must have isolated bucket from auth_public, got %d", target.method, target.path, rec.Code)
		}
	}
}
