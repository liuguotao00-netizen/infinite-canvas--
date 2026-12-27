package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
)

func TestAIVideoContentRejectsInvalidIDs(t *testing.T) {
	for _, id := range []string{"..", "a..b", "a/b", "a%2Fb", "a?x=1", "", strings.Repeat("a", 129), "a b"} {
		if validAIVideoID(id) {
			t.Fatalf("非法 id 不应通过白名单: %q", id)
		}
	}
	for _, id := range []string{"video_123-abc.v2", "A1"} {
		if !validAIVideoID(id) {
			t.Fatalf("合法 id 应通过: %q", id)
		}
	}
	endpoints := proxyTestEndpoints(t)
	recorder := httptest.NewRecorder()
	endpoints.AIVideoContent(recorder, httptest.NewRequest(http.MethodGet, "/", nil), "../admin")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", recorder.Code)
	}
}

func TestAIVideoContentRequiresOwnership(t *testing.T) {
	endpoints := proxyTestEndpoints(t)
	endpoints.UserFromContext = func(context.Context) (AuthUser, bool) { return AuthUser{ID: "u1"}, true }
	endpoints.OwnsVideoTask = func(userID, id string) (bool, error) { return false, nil }
	recorder := httptest.NewRecorder()
	endpoints.AIVideoContent(recorder, httptest.NewRequest(http.MethodGet, "/?model=m", nil), "other-users-video")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("他人视频应 404，实际 %d", recorder.Code)
	}
	endpoints.OwnsVideoTask = func(userID, id string) (bool, error) { return false, errors.New("db down") }
	recorder = httptest.NewRecorder()
	endpoints.AIVideoContent(recorder, httptest.NewRequest(http.MethodGet, "/?model=m", nil), "v1")
	if recorder.Code == http.StatusOK || strings.Contains(recorder.Body.String(), "db down") {
		t.Fatalf("归属校验失败不得放行或泄露原文: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestAIProxyErrorLogRedactsQueryCredentials(t *testing.T) {
	var logged logsdto.ApiCallLog
	endpoints := fakeAIEndpoints(t, nil)
	endpoints.AiUseCases.LogUpstreamCall = func(_ context.Context, call logsdto.ApiCallLog) { logged = call }
	endpoints.AiUseCases.HTTPClientForChannel = func(channelsdto.ModelChannel) *http.Client {
		return &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New(`Get "https://user:pw@up.example/v?key=SECRETKEY&api_key=A1&access_token=T1&x=1": boom`)
		})}
	}
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://up.example/v?key=SECRETKEY", nil)
	endpoints.copyAIResponse(httptest.NewRecorder(), request, testProxyChannel("https://up.example"), apiLogContext{Context: context.Background()}, nil)
	for _, leak := range []string{"SECRETKEY", "A1", "T1", "pw@"} {
		if strings.Contains(logged.Error, leak) {
			t.Fatalf("api_call_logs.error 泄露 %q: %s", leak, logged.Error)
		}
	}
	if !strings.Contains(logged.Error, "x=1") {
		t.Fatalf("非敏感参数应保留: %s", logged.Error)
	}
}

func TestSummarizeMultipartAIRequestInvalidInputDoesNotPanic(t *testing.T) {
	if got := summarizeMultipartAIRequest([]byte("x"), "multipart/form-data"); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := summarizeMultipartAIRequest([]byte("garbage"), "multipart/form-data; boundary=b"); got != "" {
		t.Fatalf("got %q", got)
	}
}
