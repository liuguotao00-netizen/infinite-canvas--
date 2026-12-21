package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/modules/auth/sessionhttp"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

func csrfRequest(method, path string) *http.Request {
	return httptest.NewRequest(method, "http://canvas.example.com"+path, nil)
}

func TestRequestNeedsCSRFMatrix(t *testing.T) {
	previousBase := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = previousBase })

	cookieRequest := func(method, path string) *http.Request {
		request := csrfRequest(method, path)
		request.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "token"})
		return request
	}
	cases := []struct {
		name    string
		request *http.Request
		want    bool
	}{
		{name: "GET with cookie is safe", request: cookieRequest(http.MethodGet, "/api/v1/tasks"), want: false},
		{name: "HEAD is safe", request: cookieRequest(http.MethodHead, "/api/v1/tasks"), want: false},
		{name: "POST with cookie requires csrf", request: cookieRequest(http.MethodPost, "/api/v1/tasks"), want: true},
		{name: "DELETE with cookie requires csrf", request: cookieRequest(http.MethodDelete, "/api/v1/tasks/1"), want: true},
		{name: "login path requires csrf even without cookie", request: csrfRequest(http.MethodPost, "/api/auth/login"), want: true},
		{name: "register path requires csrf", request: csrfRequest(http.MethodPost, "/api/auth/register"), want: true},
		{name: "sms send requires csrf", request: csrfRequest(http.MethodPost, "/api/auth/sms/send"), want: true},
		{name: "sms verify requires csrf", request: csrfRequest(http.MethodPost, "/api/auth/sms/verify"), want: true},
		{name: "password reset requires csrf", request: csrfRequest(http.MethodPost, "/api/auth/password/reset"), want: true},
		{name: "refresh requires csrf", request: csrfRequest(http.MethodPost, "/api/auth/refresh"), want: true},
		{name: "logout requires csrf", request: csrfRequest(http.MethodPost, "/api/auth/logout"), want: true},
		{name: "token path is exempt", request: csrfRequest(http.MethodPost, "/api/auth/token"), want: false},
		{name: "token refresh path is exempt", request: csrfRequest(http.MethodPost, "/api/auth/token/refresh"), want: false},
		{name: "token revoke path is exempt", request: csrfRequest(http.MethodPost, "/api/auth/token/revoke"), want: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := RequestNeedsCSRF(testCase.request); got != testCase.want {
				t.Fatalf("RequestNeedsCSRF = %v, want %v", got, testCase.want)
			}
		})
	}

	// 合法 Bearer 机器请求跳过 CSRF；非法 Authorization scheme 不能绕过。
	bearer := csrfRequest(http.MethodPost, "/api/v1/tasks")
	bearer.Header.Set("Authorization", "Bearer header.payload.signature")
	if RequestNeedsCSRF(bearer) {
		t.Fatal("valid bearer machine request should skip CSRF")
	}
	invalid := csrfRequest(http.MethodPost, "/api/v1/tasks")
	invalid.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	if !RequestNeedsCSRF(invalid) {
		t.Fatal("non-bearer authorization must not bypass CSRF")
	}
}

func TestValidateCSRFOriginRefererMatrix(t *testing.T) {
	previousBase := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = previousBase })

	sameOrigin := csrfRequest(http.MethodPost, "/api/v1/tasks")
	sameOrigin.Host = "canvas.example.com"
	sameOrigin.Header.Set("Origin", "https://canvas.example.com")
	if err := ValidateCSRF(sameOrigin); err != nil {
		t.Fatalf("same origin should pass: %v", err)
	}

	refererOnly := csrfRequest(http.MethodPost, "/api/v1/tasks")
	refererOnly.Host = "canvas.example.com"
	refererOnly.Header.Set("Referer", "https://canvas.example.com/workspace")
	if err := ValidateCSRF(refererOnly); err != nil {
		t.Fatalf("same-origin referer should pass: %v", err)
	}

	for _, testCase := range []struct {
		name   string
		origin string
		ref    string
	}{
		{name: "missing origin and referer"},
		{name: "null origin", origin: "null"},
		{name: "cross origin", origin: "https://evil.example.com"},
		{name: "cross referer", ref: "https://evil.example.com/page"},
		{name: "invalid referer", ref: "not-a-url"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := csrfRequest(http.MethodPost, "/api/v1/tasks")
			request.Host = "canvas.example.com"
			if testCase.origin != "" {
				request.Header.Set("Origin", testCase.origin)
			}
			if testCase.ref != "" {
				request.Header.Set("Referer", testCase.ref)
			}
			if err := ValidateCSRF(request); err == nil {
				t.Fatal("expected CSRF rejection")
			}
		})
	}
}

// newCSRFTestEngine 构造真实 Gin 路由：全局 CSRF 中间件 + 写请求 handler，返回是否被调用计数。
func newCSRFTestEngine(called *int) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(CSRFMiddleware())
	engine.POST("/api/v1/tasks", func(c *gin.Context) {
		*called++
		c.JSON(http.StatusOK, gin.H{"code": 0})
	})
	engine.POST("/api/auth/login", func(c *gin.Context) {
		*called++
		c.JSON(http.StatusOK, gin.H{"code": 0})
	})
	return engine
}

func assertCSRFRejected(t *testing.T, recorder *httptest.ResponseRecorder, called int) {
	t.Helper()
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if called != 0 {
		t.Fatalf("handler called %d times after CSRF rejection", called)
	}
	var body struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid envelope: %v body=%s", err, recorder.Body.String())
	}
	if body.Code != 1 || body.Reason != string(kernel.ReasonCSRFFailed) {
		t.Fatalf("envelope = %+v", body)
	}
}

func TestCSRFMiddlewareAbortsCrossSiteWrite(t *testing.T) {
	previousBase := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = previousBase })

	called := 0
	engine := newCSRFTestEngine(&called)

	// 跨站 Cookie 写请求：403 且 handler 调用计数为 0（无任何副作用）。
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/v1/tasks", nil)
	request.Host = "canvas.example.com"
	request.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "token"})
	request.Header.Set("Origin", "https://evil.example.com")
	engine.ServeHTTP(recorder, request)
	assertCSRFRejected(t, recorder, called)

	// 缺失 Origin/Referer 的 Cookie 写请求同样被拒绝且不执行 handler。
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/v1/tasks", nil)
	request.Host = "canvas.example.com"
	request.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "token"})
	engine.ServeHTTP(recorder, request)
	assertCSRFRejected(t, recorder, called)

	// 跨站调用会写 Cookie 的登录端点：403 且 handler 未被调用。
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/login", nil)
	request.Host = "canvas.example.com"
	request.Header.Set("Origin", "https://evil.example.com")
	engine.ServeHTTP(recorder, request)
	assertCSRFRejected(t, recorder, called)

	// 同源写请求正常执行。
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/login", nil)
	request.Host = "canvas.example.com"
	request.Header.Set("Origin", "https://canvas.example.com")
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || called != 1 {
		t.Fatalf("same-origin status=%d called=%d body=%s", recorder.Code, called, recorder.Body.String())
	}

	// 合法 Bearer 机器请求跳过 CSRF 正常执行。
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/v1/tasks", nil)
	request.Host = "canvas.example.com"
	request.AddCookie(&http.Cookie{Name: sessionhttp.AccessTokenCookieName, Value: "token"})
	request.Header.Set("Authorization", "Bearer header.payload.signature")
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || called != 2 {
		t.Fatalf("bearer status=%d called=%d body=%s", recorder.Code, called, recorder.Body.String())
	}
}
