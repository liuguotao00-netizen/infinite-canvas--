package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
)

// TestBridgeWebRoutesStorageReadOnlyGuard 验证 Bridge Web 写路由在存储只读态下被中间件拦截，而自救/取消/吊销路由放行。
func TestBridgeWebRoutesStorageReadOnlyGuard(t *testing.T) {
	authUser := usersdto.AuthUser{ID: "u-br-ro", Username: "brro", Role: usersdto.UserRoleUser}
	readOnlyErr := kernel.NewBusinessError(kernel.ReasonStorageReadOnly, "存储空间超额，当前为只读模式")
	engine := New(Deps{
		CurrentUser: func(_ context.Context, token string) (usersdto.AuthUser, bool) {
			return authUser, token == "session-jwt-token"
		},
		RequireWritable: func(userID string) error {
			if userID == authUser.ID {
				return readOnlyErr
			}
			return nil
		},
	})

	call := func(method, path string) (*httptest.ResponseRecorder, string) {
		req := httptest.NewRequest(method, "http://canvas.example.com"+path, strings.NewReader(`{}`))
		req.Host = "canvas.example.com"
		req.Header.Set("Authorization", "Bearer session-jwt-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		var env struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		return rec, env.Reason
	}

	// 写路由必须拦截返回 403 storage_read_only
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/bridge/device-authorizations/approve"},
		{http.MethodPatch, "/api/bridge/devices/dev-1"},
		{http.MethodPost, "/api/bridge/jobs"},
	} {
		rec, reason := call(tc.method, tc.path)
		if rec.Code != http.StatusForbidden || reason != string(kernel.ReasonStorageReadOnly) {
			t.Fatalf("%s %s expected 403 storage_read_only, got status=%d reason=%q body=%s",
				tc.method, tc.path, rec.Code, reason, rec.Body.String())
		}
	}

	// 自救/取消/吊销路由在存储只读态下必须绕过只读中间件进入 handler
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodDelete, "/api/bridge/devices/dev-1"},
		{http.MethodPost, "/api/bridge/jobs/job-1/cancel"},
		{http.MethodPost, "/api/bridge/jobs/job-1/reconcile"},
	} {
		rec, reason := call(tc.method, tc.path)
		if rec.Code == http.StatusForbidden && reason == string(kernel.ReasonStorageReadOnly) {
			t.Fatalf("%s %s should bypass storage_read_only, got 403 body=%s", tc.method, tc.path, rec.Body.String())
		}
	}
}
