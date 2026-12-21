package observability

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"mfncanvas/internal/platform/config"

	"github.com/gin-gonic/gin"
)

func TestRedactSensitiveAttrsAndDSN(t *testing.T) {
	attr := redactAttr(nil, slog.String("database_password", "secret"))
	if attr.Value.String() != "[REDACTED]" {
		t.Fatalf("password attr = %q", attr.Value.String())
	}
	safe := redactAttr(nil, slog.String("model", "gpt"))
	if safe.Value.String() != "gpt" {
		t.Fatalf("safe attr changed: %q", safe.Value.String())
	}
	group := slog.Group("token", slog.String("value", "x"))
	if redacted := redactAttr(nil, group); redacted.Value.Kind() != slog.KindGroup {
		t.Fatalf("group attr should be preserved")
	}
	if got := RedactString("postgres://user:pass@localhost/db"); !strings.Contains(got, "user:[REDACTED]@") || strings.Contains(got, "pass") {
		t.Fatalf("redacted DSN = %q", got)
	}
	for input, forbidden := range map[string]string{
		"Authorization: Bearer abc.def.ghi":         "abc.def.ghi",
		"https://api.test/path?token=secret123&x=1": "secret123",
		"open failed password=hunter2":              "hunter2",
	} {
		if got := RedactString(input); strings.Contains(got, forbidden) {
			t.Fatalf("RedactString(%q) = %q leaked %q", input, got, forbidden)
		}
	}
	if attr := redactAttr(nil, slog.Any("err", errors.New("dial postgres://u:topsecret@db/x"))); strings.Contains(attr.Value.String(), "topsecret") {
		t.Fatalf("error attr not redacted: %q", attr.Value.String())
	}
	logger := NewLogger(config.Config{LogLevel: "debug", LogFormat: "json"})
	if logger == nil {
		t.Fatal("NewLogger returned nil")
	}
}

func TestHealthProbes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	var checkCalls atomic.Int32
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	health := NewHealth(logger, metrics, ReadyCheck{Name: "database", Fn: func(context.Context) error {
		checkCalls.Add(1)
		return nil
	}})

	engine := gin.New()
	engine.GET("/healthz", health.Liveness())
	engine.GET("/readyz", health.Readiness())

	// 存活探针不应触发任何依赖检查。
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d", rec.Code)
	}
	if checkCalls.Load() != 0 {
		t.Fatalf("healthz should not call checks, calls=%d", checkCalls.Load())
	}

	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("readyz status = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["status"] != "ok" {
		t.Fatalf("readyz payload = %v", payload)
	}

	// 关停后立即返回 503。
	health.SetShuttingDown()
	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("shutdown readyz status = %d", rec.Code)
	}
}

func TestReadinessFailureDoesNotExposeError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	health := NewHealth(logger, NewMetrics(), ReadyCheck{Name: "redis", Fn: func(context.Context) error {
		return errors.New("password=secret connection refused")
	}})
	engine := gin.New()
	engine.GET("/readyz", health.Readiness())
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "secret") || strings.Contains(body, "connection refused") {
		t.Fatalf("readyz leaked error detail: %s", body)
	}
}

func TestRequestIDRecoverAndMetricsMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	metrics := NewMetrics()
	engine := gin.New()
	engine.Use(RequestID(), AccessLog(logger), MetricsMiddleware(metrics), Recover(logger))
	engine.GET("/echo", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"request_id": RequestIDFromContext(c.Request.Context()),
			"trace_id":   TraceIDFromContext(c.Request.Context()),
		})
	})
	engine.GET("/panic", func(c *gin.Context) {
		panic("boom")
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/echo", nil)
	req.Header.Set("X-Request-ID", "req-123")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("echo status = %d", rec.Code)
	}
	if rec.Header().Get("X-Request-ID") != "req-123" {
		t.Fatalf("response request id = %q", rec.Header().Get("X-Request-ID"))
	}
	if !strings.Contains(rec.Body.String(), "req-123") {
		t.Fatalf("context request id missing: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set("X-Request-ID", "bad id\ninjection")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d", rec.Code)
	}
	if strings.Contains(rec.Header().Get("X-Request-ID"), " ") || strings.Contains(rec.Header().Get("X-Request-ID"), "\n") {
		t.Fatalf("invalid request id was accepted: %q", rec.Header().Get("X-Request-ID"))
	}
	if !strings.Contains(rec.Body.String(), `"code":1`) {
		t.Fatalf("panic response body = %s", rec.Body.String())
	}
}

func TestMetricsEndpointToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	metrics.WorkersActive.WithLabelValues("demo").Set(1)
	engine := gin.New()
	engine.GET("/metrics", MetricsHandler(metrics, "top-secret"))

	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer top-secret")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "worker_running") {
		t.Fatalf("metrics body missing collector: %s", rec.Body.String())
	}

	// 独立注册表允许多实例，不触发 prometheus 重复注册 panic。
	_ = NewMetrics()
}

func TestMetricsNilSafeAndNewCollectors(t *testing.T) {
	var missing *Metrics
	missing.IncTaskCreateResult("created")
	missing.IncBillingReviewAction("settle", "settled")
	missing.IncTaskCleanupResult("resource", "retained")
	missing.SetWorkerPendingItems("task_content_cleanup", 2)

	metrics := NewMetrics()
	metrics.IncTaskCreateResult("replayed")
	metrics.IncBillingReviewAction("refund", "failed")
	metrics.IncTaskCleanupResult("hidden_task", "skipped")
	metrics.SetWorkerPendingItems("task_content_cleanup", 3)
	if got := metrics.SampleValue("task_create_results_total", map[string]string{"result": "replayed"}); got != 1 {
		t.Fatalf("task_create_results_total=%v", got)
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "refund", "outcome": "failed"}); got != 1 {
		t.Fatalf("billing_review_actions_total=%v", got)
	}
	if got := metrics.SampleValue("task_cleanup_results_total", map[string]string{"kind": "hidden_task", "result": "skipped"}); got != 1 {
		t.Fatalf("task_cleanup_results_total=%v", got)
	}
	if got := metrics.SampleValue("worker_pending_items", map[string]string{"queue": "task_content_cleanup"}); got != 3 {
		t.Fatalf("worker_pending_items=%v", got)
	}
}
