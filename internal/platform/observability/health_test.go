package observability

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newHealthEngine(health *Health) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/healthz", health.Liveness())
	engine.GET("/readyz", health.Readiness())
	return engine
}

func TestObservabilityHealthEndpoints(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	metrics := NewMetrics()
	checks := []ReadyCheck{
		{Name: "database", Fn: func(context.Context) error { return nil }},
		{Name: "redis", Fn: func(context.Context) error { return nil }},
		{Name: "migrations", Fn: func(context.Context) error { return nil }},
		{Name: "workers", Fn: func(context.Context) error { return nil }},
	}
	health := NewHealth(logger, metrics, checks...)
	engine := newHealthEngine(health)

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"status":"ok"`) {
		t.Fatalf("healthz = %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("readyz = %d %s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, name := range []string{"database", "redis", "migrations", "workers"} {
		if !strings.Contains(body, `"`+name+`":"ok"`) {
			t.Fatalf("readyz missing check %s: %s", name, body)
		}
	}
}

func TestObservabilityReadinessFailuresAndShutdown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	metrics := NewMetrics()

	engine := newHealthEngine(NewHealth(logger, metrics,
		ReadyCheck{Name: "database", Fn: func(context.Context) error { return nil }},
		ReadyCheck{Name: "redis", Fn: func(context.Context) error { return errors.New("redis down") }},
		ReadyCheck{Name: "migrations", Fn: func(context.Context) error { return errors.New("database migration pending") }},
		ReadyCheck{Name: "workers", Fn: func(context.Context) error { return nil }},
	))
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("failing readiness status = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"redis":"failed"`) || !strings.Contains(body, `"migrations":"failed"`) {
		t.Fatalf("failing checks not reported: %s", body)
	}
	// 错误细节只写日志，绝不回显给 HTTP 调用方。
	if strings.Contains(body, "redis down") || strings.Contains(body, "migration pending") {
		t.Fatalf("readiness leaked internal error detail: %s", body)
	}

	health := NewHealth(logger, metrics, ReadyCheck{Name: "database", Fn: func(context.Context) error { return nil }})
	health.SetShuttingDown()
	engine = newHealthEngine(health)
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "shutting_down") {
		t.Fatalf("shutdown readiness = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestObservabilityMetricsTextAndToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	// 触发核心指标，确认暴露名称稳定。
	metrics.HTTPRequestsTotal.WithLabelValues("GET", "/healthz", "200").Inc()
	metrics.HTTPRequestDuration.WithLabelValues("GET", "/healthz", "200").Observe(0.01)
	metrics.HTTPInflight.Set(0)
	metrics.WorkersActive.WithLabelValues("worker").Set(1)
	metrics.WorkerTasksTotal.WithLabelValues("worker", "ok").Inc()
	metrics.WorkerTaskDuration.WithLabelValues("worker").Observe(0.01)
	metrics.TaskStateTransitions.WithLabelValues("image", "queued", "running").Inc()
	metrics.StorageOperations.WithLabelValues("local", "put", "ok").Inc()
	metrics.StorageJobBacklog.WithLabelValues("deletion", "pending").Set(0)
	metrics.APILogDrops.WithLabelValues("queue_full").Inc()
	metrics.PluginReloads.WithLabelValues("ok").Inc()
	metrics.DBPingFailures.WithLabelValues("primary").Inc()
	metrics.IncTaskCreateResult("created")
	metrics.IncBillingReviewAction("reconcile", "processing")
	metrics.IncTaskCleanupResult("draft", "deleted")
	metrics.SetWorkerPendingItems("task_billing_reconcile", 0)
	metrics.IncGoroutinePanic("health_readyz")

	engine := gin.New()
	engine.GET("/metrics", MetricsHandler(metrics, ""))
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", recorder.Code)
	}
	text := recorder.Body.String()
	for _, name := range []string{
		"http_requests_total", "http_request_duration_seconds", "http_inflight_requests",
		"worker_running", "worker_tasks_total", "worker_task_duration_seconds",
		"task_state_transitions_total", "storage_operations_total", "storage_job_backlog",
		"api_log_drops_total", "plugin_reload_total", "db_ping_failures_total",
		"task_create_results_total", "billing_review_actions_total",
		"task_cleanup_results_total", "worker_pending_items",
		"mfncanvas_goroutine_panics_total",
	} {
		if !strings.Contains(text, name) {
			t.Fatalf("metrics output missing %s", name)
		}
	}

	protected := gin.New()
	protected.Use(func(c *gin.Context) { c.Next() })
	protected.GET("/metrics", MetricsHandler(metrics, "secret-token"))
	recorder = httptest.NewRecorder()
	protected.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusUnauthorized || recorder.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("metrics without token = %d headers=%v", recorder.Code, recorder.Header())
	}
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	request.Header.Set("Authorization", "Bearer wrong-token")
	recorder = httptest.NewRecorder()
	protected.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("metrics wrong token = %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	request.Header.Set("Authorization", "Bearer secret-token")
	recorder = httptest.NewRecorder()
	protected.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "http_requests_total") {
		t.Fatalf("metrics valid token = %d", recorder.Code)
	}
}

// TestObservabilityReadinessProbePanicDoesNotHangOrCrash 验证 /readyz 并发探针发生 panic 时，
// 不崩溃进程、不卡超时、立即转为 failed 返回 503 且递增 panic 与失败指标。
func TestObservabilityReadinessProbePanicDoesNotHangOrCrash(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil))
	metrics := NewMetrics()
	health := NewHealth(logger, metrics,
		ReadyCheck{Name: "database", Fn: func(context.Context) error { return nil }},
		ReadyCheck{Name: "panicking", Fn: func(context.Context) error { panic("secret_db_crash_password=abc") }},
	)
	health.timeout = 2 * time.Second
	engine := newHealthEngine(health)

	start := time.Now()
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	elapsed := time.Since(start)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("panicking readiness status = %d, want 503", recorder.Code)
	}
	if elapsed >= health.timeout/2 {
		t.Fatalf("panicking probe should return immediately rather than wait for timeout, elapsed=%v", elapsed)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"database":"ok"`) || !strings.Contains(body, `"panicking":"failed"`) {
		t.Fatalf("unexpected readiness body: %s", body)
	}
	if strings.Contains(body, "secret_db_crash") {
		t.Fatalf("readiness response leaked panic detail: %s", body)
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "health_readyz"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{health_readyz} = %v, want 1", got)
	}
	if got := metrics.SampleValue("readiness_check_failures_total", map[string]string{"check": "panicking"}); got != 1 {
		t.Fatalf("readiness_check_failures_total{panicking} = %v, want 1", got)
	}
}
