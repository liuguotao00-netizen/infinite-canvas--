package observability

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestObservabilityRequestIDAndRecoverEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	metrics := NewMetrics()
	engine := gin.New()
	engine.Use(RequestID(), AccessLog(logger), MetricsMiddleware(metrics), Recover(logger))
	engine.GET("/users/:id", func(c *gin.Context) {
		if c.Param("id") == "panic" {
			panic("sensitive secret stack detail")
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	request := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	request.Header.Set("X-Request-ID", "req-safe_1")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("ok route status = %d", recorder.Code)
	}
	if recorder.Header().Get("X-Request-ID") != "req-safe_1" || recorder.Header().Get("X-Trace-ID") == "" {
		t.Fatalf("correlation headers missing: %v", recorder.Header())
	}

	// 非法字符的传入请求 ID 必须被丢弃并重新生成，防日志注入。
	bad := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	bad.Header.Set("X-Request-ID", "bad id\ninjected")
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, bad)
	generated := recorder.Header().Get("X-Request-ID")
	if generated == "" || strings.Contains(generated, " ") || strings.Contains(generated, "\n") {
		t.Fatalf("unsafe request id accepted: %q", generated)
	}

	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users/panic", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "sensitive secret") {
		t.Fatalf("panic detail leaked: %s", recorder.Body.String())
	}
	var envelope struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
		Msg    string `json:"msg"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 1 || envelope.Reason != "internal" || envelope.Msg == "" {
		t.Fatalf("unexpected panic envelope: %+v", envelope)
	}

	// 路由标签使用模板（/users/:id）而不是字面量 /users/42，避免高基数。
	metricsRecorder := httptest.NewRecorder()
	prom := gin.New()
	prom.GET("/metrics", MetricsHandler(metrics, ""))
	prom.ServeHTTP(metricsRecorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(metricsRecorder.Body.String(), `route="/users/:id"`) {
		t.Fatalf("metric route template missing: %s", metricsRecorder.Body.String())
	}
	if !strings.Contains(metricsRecorder.Body.String(), `http_requests_total{method="GET",route="/users/:id",status="500"} 1`) {
		t.Fatalf("panic request should be counted as 500 metric: %s", metricsRecorder.Body.String())
	}
}

func TestAccessLogOmitsRawShareTokenPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logBuffer strings.Builder
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	engine := gin.New()
	engine.Use(RequestID(), AccessLog(logger))
	engine.GET("/api/public/canvas-shares/:token", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/public/canvas-shares/super-secret-share-token", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	logged := logBuffer.String()
	if strings.Contains(logged, "super-secret-share-token") {
		t.Fatalf("access log leaked share token path: %s", logged)
	}
	if !strings.Contains(logged, `route=/api/public/canvas-shares/:token`) {
		t.Fatalf("access log missing route template: %s", logged)
	}
}

func TestMetricsHandlerRequiresBearerToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	engine := gin.New()
	engine.GET("/metrics", MetricsHandler(metrics, "secret-metrics-token"))
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("metrics without token status = %d", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	request.Header.Set("Authorization", "Bearer secret-metrics-token")
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("metrics with token status = %d", recorder.Code)
	}
}
