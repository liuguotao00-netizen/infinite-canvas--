package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	agentapp "mfncanvas/internal/modules/agent/application"
	agenthandler "mfncanvas/internal/modules/agent/handler"
	generationhandler "mfncanvas/internal/modules/generation/handler"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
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
	for _, path := range []string{
		"/api/admin/users",
		"/api/admin/channels",
		"/api/admin/settings/basic",
		"/api/admin/settings/payment",
		"/api/admin/settings/public",
		"/api/admin/settings/sms",
		"/api/admin/settings/storage",
		"/api/admin/api-logs",
		"/api/admin/client-diagnostics",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "http://canvas.example.com"+path, nil)
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized && recorder.Code != http.StatusForbidden {
			t.Fatalf("%s without auth status = %d body=%s", path, recorder.Code, recorder.Body.String())
		}
	}
	// 旧整包路由 GET /api/admin/settings 与全量覆写渠道路由 GET/POST /api/admin/settings/channels 已彻底下线。
	for _, removed := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/admin/settings"},
		{http.MethodGet, "/api/admin/settings/channels"},
		{http.MethodPost, "/api/admin/settings/channels"},
	} {
		legacyRec := httptest.NewRecorder()
		legacyReq := httptest.NewRequest(removed.method, "http://canvas.example.com"+removed.path, nil)
		engine.ServeHTTP(legacyRec, legacyReq)
		if legacyRec.Code != http.StatusNotFound {
			t.Fatalf("removed %s %s should return 404, got %d body=%s", removed.method, removed.path, legacyRec.Code, legacyRec.Body.String())
		}
	}
}

func TestStorageReadOnlyAllowsCancelAndRejectsRemovedEndpoints(t *testing.T) {
	authUser := usersdto.AuthUser{ID: "u-ro", Username: "readonly-user", Role: "user"}
	readOnlyErr := kernel.NewBusinessError(kernel.ReasonStorageReadOnly, "存储空间超额，当前为只读模式")
	var cancelledTaskID string
	engine := New(Deps{
		CurrentUser: func(_ context.Context, token string) (usersdto.AuthUser, bool) {
			if token == "valid-token" {
				return authUser, true
			}
			return usersdto.AuthUser{}, false
		},
		RequireWritable: func(userID string) error {
			if userID == authUser.ID {
				return readOnlyErr
			}
			return nil
		},
		Generation: generationhandler.Endpoints{
			UserFromContext: func(ctx context.Context) (userprincipal.AuthUser, bool) {
				u, ok := userssvc.UserFromContext(ctx)
				return u, ok
			},
			TasksUseCases: generationhandler.TasksUseCases{
				CancelTask: func(_ userprincipal.Actor, id string) error {
					cancelledTaskID = id
					return nil
				},
			},
		},
		Agent: agenthandler.Endpoints{
			Runs: &agentapp.Service{},
			UserFromContext: func(ctx context.Context) (userprincipal.AuthUser, bool) {
				u, ok := userssvc.UserFromContext(ctx)
				return u, ok
			},
		},
	})

	post := func(path, body string) (*httptest.ResponseRecorder, string) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "http://canvas.example.com"+path, strings.NewReader(body))
		request.Host = "canvas.example.com"
		request.Header.Set("Authorization", "Bearer valid-token")
		request.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(recorder, request)
		var env struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &env)
		return recorder, env.Reason
	}

	// 1. 取消任务在存储只读态必须放行。
	if rec, reason := post("/api/v1/tasks/t-cancel-1/cancel", `{}`); rec.Code != http.StatusOK || cancelledTaskID != "t-cancel-1" {
		t.Fatalf("cancel task blocked: status=%d reason=%s body=%s", rec.Code, reason, rec.Body.String())
	}

	// 2. 已硬切下线的切线暂停确认与拆层计划路由必须返回 404。
	for _, removedPath := range []string{"/api/v1/tasks/t1/route-switch", "/api/v1/generation/plans/p-cancel-1/cancel"} {
		if rec, _ := post(removedPath, `{}`); rec.Code != http.StatusNotFound {
			t.Fatalf("removed endpoint %s should return 404, got %d body=%s", removedPath, rec.Code, rec.Body.String())
		}
	}

	// 3. Agent 只读查询与拒绝审批放行，批准审批被存储只读拦截。
	if rec, reason := post("/api/v1/agent/actions/query", `{}`); rec.Code == http.StatusForbidden || reason == string(kernel.ReasonStorageReadOnly) {
		t.Fatalf("agent actions/query should bypass storage_read_only: status=%d reason=%s body=%s", rec.Code, reason, rec.Body.String())
	}
	if rec, reason := post("/api/v1/agent/actions/decide", `{"decision":"rejected"}`); rec.Code == http.StatusForbidden || reason == string(kernel.ReasonStorageReadOnly) {
		t.Fatalf("agent decide reject should bypass storage_read_only: status=%d reason=%s body=%s", rec.Code, reason, rec.Body.String())
	}
	if rec, reason := post("/api/v1/agent/actions/decide", `{"decision":"approved"}`); rec.Code != http.StatusForbidden || reason != string(kernel.ReasonStorageReadOnly) {
		t.Fatalf("agent decide approve should be blocked by storage_read_only: status=%d reason=%s body=%s", rec.Code, reason, rec.Body.String())
	}

	// 4. Agent 取消 Run 路由已移出 v1Writable（不触发 StorageReadOnly 中间件）。
	agentCancelEngine := New(Deps{
		CurrentUser: func(_ context.Context, token string) (usersdto.AuthUser, bool) {
			return authUser, token == "valid-token"
		},
		RequireWritable: func(string) error { return readOnlyErr },
		Agent:           agenthandler.Endpoints{}, // UserFromContext 为空，若绕过中间件进入 handler 返回 401 而非 403 storage_read_only
	})
	recCancelRun := httptest.NewRecorder()
	reqCancelRun := httptest.NewRequest(http.MethodPost, "http://canvas.example.com/api/v1/agent/runs/r1/cancel", nil)
	reqCancelRun.Host = "canvas.example.com"
	reqCancelRun.Header.Set("Authorization", "Bearer valid-token")
	agentCancelEngine.ServeHTTP(recCancelRun, reqCancelRun)
	if recCancelRun.Code == http.StatusForbidden {
		t.Fatalf("agent cancel run should bypass storage_read_only: status=%d body=%s", recCancelRun.Code, recCancelRun.Body.String())
	}

	// 5. 对照组：新建生成任务与 Agent 单步画布撤销仍挂载在 v1Writable，受存储只读拦截。
	if rec, reason := post("/api/v1/tasks", `{}`); rec.Code != http.StatusForbidden || reason != string(kernel.ReasonStorageReadOnly) {
		t.Fatalf("create task must stay blocked by storage_read_only: status=%d reason=%s body=%s", rec.Code, reason, rec.Body.String())
	}
	if rec, reason := post("/api/v1/agent/runs/r1/undo", `{"stepId":"c1","expectedSnapshotHash":"`+strings.Repeat("a", 64)+`"}`); rec.Code != http.StatusForbidden || reason != string(kernel.ReasonStorageReadOnly) {
		t.Fatalf("agent run undo must stay blocked by storage_read_only: status=%d reason=%s body=%s", rec.Code, reason, rec.Body.String())
	}

	// 6. HIGH-19：5 个纯只读 POST 路由（及 /assets/by-resource-keys）已从 v1Writable 移至 v1，
	// 存储只读态下绝不可返回 403 storage_read_only，且必须真实进入 handler。
	for _, readOnlyPost := range []string{
		"/api/v1/assets/batch",
		"/api/v1/assets/by-resource-keys",
		"/api/v1/model-catalog",
		"/api/v1/model-catalog/quote",
		"/api/v1/models/available",
		"/api/v1/models/model-1/quote",
		"/api/v1/diagnostics/client-reports",
	} {
		rec, reason := post(readOnlyPost, `{}`)
		if rec.Code == http.StatusForbidden && reason == string(kernel.ReasonStorageReadOnly) {
			t.Fatalf("read-only POST %s must bypass storage_read_only, got status=%d reason=%s body=%s", readOnlyPost, rec.Code, reason, rec.Body.String())
		}
	}
}
