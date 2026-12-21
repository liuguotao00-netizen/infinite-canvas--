package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestRoutesNoDuplicateMethodPath(t *testing.T) {
	engine := New(Deps{})
	seen := map[string]bool{}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if seen[key] {
			t.Fatalf("duplicate route: %s", key)
		}
		seen[key] = true
	}
}

func TestRoutesGlobalSnapshot(t *testing.T) {
	engine := New(Deps{})
	lines := make([]string, 0, len(engine.Routes()))
	for _, route := range engine.Routes() {
		lines = append(lines, route.Method+" "+route.Path)
	}
	sort.Strings(lines)
	got := strings.Join(lines, "\n") + "\n"
	goldenPath := filepath.Join("testdata", "routes.golden")
	if os.Getenv("UPDATE_ROUTES_GOLDEN") == "1" {
		if strings.TrimSpace(os.Getenv("CI")) != "" || strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")) != "" {
			t.Fatal("CI 环境禁止设置 UPDATE_ROUTES_GOLDEN=1：路由快照变化必须经本地显式确认并评审后提交")
		}
		if os.Getenv("ROUTES_GOLDEN_CONFIRM") != "1" {
			t.Fatal("更新路由快照需显式设置 ROUTES_GOLDEN_CONFIRM=1 确认行为变化已评审")
		}
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read route snapshot (本地更新：UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1 go test ./internal/transport/router): %v", err)
	}
	if string(want) != got {
		t.Fatalf("route snapshot changed: 本地确认后执行 UPDATE_ROUTES_GOLDEN=1 ROUTES_GOLDEN_CONFIRM=1 go test ./internal/transport/router")
	}
	if len(lines) < 100 {
		t.Fatalf("suspiciously few routes registered: %d", len(lines))
	}
	if os.Getenv("ROUTES_GOLDEN_CONFIRM") == "1" && os.Getenv("UPDATE_ROUTES_GOLDEN") != "1" {
		t.Fatal("ROUTES_GOLDEN_CONFIRM=1 只能与 UPDATE_ROUTES_GOLDEN=1 一起显式使用")
	}
}

func TestRoutesMiddlewareAttachment(t *testing.T) {
	engine := New(Deps{})
	perform := func(method, path string, prepare func(*http.Request)) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, "http://canvas.example.com"+path, nil)
		request.Host = "canvas.example.com"
		if prepare != nil {
			prepare(request)
		}
		engine.ServeHTTP(recorder, request)
		return recorder
	}

	// 全局链路：request_id → recover → access log/metrics → cors → csrf 在健康检查可观测。
	recorder := perform(http.MethodGet, "/healthz", nil)
	if recorder.Code != http.StatusOK || recorder.Header().Get("X-Request-ID") == "" || recorder.Header().Get("X-Trace-ID") == "" {
		t.Fatalf("healthz = %d headers=%v", recorder.Code, recorder.Header())
	}

	// 写 Cookie 的认证端点缺少同源 Origin/Referer 时由全局 CSRF 中间件返回 403。
	recorder = perform(http.MethodPost, "/api/auth/login", nil)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("login without origin status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	// 携带合法同源 Origin 时通过 CSRF，进入 handler：空请求体在参数解码阶段返回 400，不再允许 500。
	recorder = perform(http.MethodPost, "/api/auth/login", func(r *http.Request) {
		r.Header.Set("Origin", "http://canvas.example.com")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("same-origin login without body status = %d body=%s", recorder.Code, recorder.Body.String())
	}

	// Bridge 路由挂载显式 Bearer 桥接鉴权中间件：无 Bearer 直接 401。
	recorder = perform(http.MethodPost, "/api/bridge/comfy/heartbeat", nil)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("bridge heartbeat without token status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	// 仅携带用户 Cookie 的请求绝不允许访问 Bridge 路由。
	recorder = perform(http.MethodPost, "/api/bridge/comfy/heartbeat", func(r *http.Request) {
		r.Header.Set("Origin", "http://canvas.example.com")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.AddCookie(&http.Cookie{Name: "mfncanvas_access", Value: "user-cookie"})
	})
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("bridge heartbeat with cookie status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestRoutesAdminGroupRequiresAuthMiddleware(t *testing.T) {
	engine := New(Deps{})
	for _, path := range []string{"/api/admin/users", "/api/admin/settings", "/api/admin/api-logs"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "http://canvas.example.com"+path, nil)
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized && recorder.Code != http.StatusForbidden {
			t.Fatalf("%s without auth status = %d body=%s", path, recorder.Code, recorder.Body.String())
		}
	}
}
