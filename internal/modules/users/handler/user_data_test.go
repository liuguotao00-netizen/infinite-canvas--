package users

import (
	"context"
	"encoding/json"
	userssvc "mfncanvas/internal/modules/users/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSaveUserModelConfigEnforces2MiBLimit(t *testing.T) {
	called := false
	endpoints := Endpoints{
		UserDataUseCases: UserDataUseCases{
			SaveCurrentUserModelConfig: func(_ context.Context, _ json.RawMessage) (userssvc.UserConfigPayload, error) {
				called = true
				return userssvc.UserConfigPayload{}, nil
			},
		},
	}

	// 超过 2 MiB 的配置载荷必须被 DecodeJSONWithLimit 直接拒绝，不进入用例层。
	oversized := `{"config":{"blob":"` + strings.Repeat("a", (2<<20)+1024) + `"}}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/user-config/model", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	endpoints.SaveUserModelConfig(rec, req)
	if rec.Code == http.StatusOK || called {
		t.Fatalf("payload > 2MiB must be rejected: status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}

	// 合法的小于 2 MiB 载荷正常放行。
	okBody := `{"config":{"defaultModel":"gpt-4o"}}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/user-config/model", strings.NewReader(okBody))
	req.Header.Set("Content-Type", "application/json")
	endpoints.SaveUserModelConfig(rec, req)
	if rec.Code != http.StatusOK || !called {
		t.Fatalf("valid payload <= 2MiB failed: status=%d called=%v body=%s", rec.Code, called, rec.Body.String())
	}
}
