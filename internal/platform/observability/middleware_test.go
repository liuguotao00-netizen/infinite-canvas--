package observability

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestMetricsMiddlewareNormalizesNonStandardHTTPMethod(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	engine := gin.New()
	engine.Use(MetricsMiddleware(metrics))
	engine.GET("/ok", func(c *gin.Context) { c.Status(http.StatusOK) })

	for _, method := range []string{"PROPFIND", "PURGE", "EVIL_CUSTOM_VERB"} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(method, "/ok", nil))
	}
	if got := metrics.SampleValue("http_requests_total", map[string]string{
		"method": "OTHER", "route": "unmatched", "status": "404",
	}); got != 3 {
		t.Fatalf("http_requests_total{method=OTHER} = %v, want 3", got)
	}
	if got := metrics.SampleValue("http_requests_total", map[string]string{
		"method": "EVIL_CUSTOM_VERB", "route": "unmatched", "status": "404",
	}); got != 0 {
		t.Fatalf("non-standard HTTP method must not appear in metric labels, got %v", got)
	}
}

func TestMetricsMiddlewareExcludesLongLivedStreamsFromDurationHistogram(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	engine := gin.New()
	engine.Use(MetricsMiddleware(metrics))
	engine.GET("/api/v1/agent/runs/:id/events", func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Status(http.StatusOK)
	})
	engine.GET("/api/v1/tasks/:id/text-events", func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Status(http.StatusOK)
	})
	engine.GET("/api/v1/canvas-projects/:id/realtime", func(c *gin.Context) {
		c.Status(http.StatusSwitchingProtocols)
	})
	engine.GET("/api/v1/stream/demo", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	engine.GET("/api/v1/ws", func(c *gin.Context) {
		c.Status(http.StatusSwitchingProtocols)
	})
	engine.GET("/api/v1/projects", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	streamRequests := []*http.Request{
		httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/r1/events", nil),
		httptest.NewRequest(http.MethodGet, "/api/v1/tasks/t1/text-events", nil),
		httptest.NewRequest(http.MethodGet, "/api/v1/canvas-projects/p1/realtime", nil),
		httptest.NewRequest(http.MethodGet, "/api/v1/stream/demo", nil),
		httptest.NewRequest(http.MethodGet, "/api/v1/ws", nil),
	}
	streamRequests[2].Header.Set("Upgrade", "websocket")
	for _, req := range streamRequests {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
	}
	// 普通短请求应同时进入计数与耗时直方图。
	normalRec := httptest.NewRecorder()
	engine.ServeHTTP(normalRec, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))

	promRec := httptest.NewRecorder()
	prom := gin.New()
	prom.GET("/metrics", MetricsHandler(metrics, ""))
	prom.ServeHTTP(promRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := promRec.Body.String()

	if !strings.Contains(body, `http_request_duration_seconds_count{method="GET",route="/api/v1/projects",status="200"} 1`) {
		t.Fatalf("normal route missing from duration histogram:\n%s", body)
	}
	for _, excludedRoute := range []string{
		`/api/v1/agent/runs/:id/events`,
		`/api/v1/tasks/:id/text-events`,
		`/api/v1/canvas-projects/:id/realtime`,
		`/api/v1/stream/demo`,
		`/api/v1/ws`,
	} {
		if strings.Contains(body, `http_request_duration_seconds_count{method="GET",route="`+excludedRoute+`"`) {
			t.Fatalf("long-lived stream route %s must be excluded from http_request_duration_seconds:\n%s", excludedRoute, body)
		}
		if !strings.Contains(body, `http_requests_total{method="GET",route="`+excludedRoute+`"`) {
			t.Fatalf("long-lived stream route %s should still be counted in http_requests_total:\n%s", excludedRoute, body)
		}
	}
}

func TestRecoverSilencesErrAbortHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logBuf strings.Builder
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	engine := gin.New()
	engine.Use(RequestID(), Recover(logger))
	engine.GET("/abort", func(c *gin.Context) {
		panic(http.ErrAbortHandler)
	})
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/abort", nil))
	if rec.Body.Len() != 0 {
		t.Fatalf("ErrAbortHandler must not write 500 JSON body, got %q", rec.Body.String())
	}
	if strings.Contains(logBuf.String(), "level=ERROR") {
		t.Fatalf("ErrAbortHandler must not log ERROR, got %s", logBuf.String())
	}
}

func TestProductionMetricsAndPoolCollectors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metrics := NewMetrics()
	if err := metrics.RegisterDBStatsFunc(func() sql.DBStats {
		return sql.DBStats{
			OpenConnections: 12,
			InUse:           5,
			Idle:            7,
			WaitCount:       3,
			WaitDuration:    250 * time.Millisecond,
		}
	}); err != nil {
		t.Fatalf("RegisterDBStatsFunc failed: %v", err)
	}
	if err := metrics.RegisterRedisPoolStatsCollector(func() *RedisPoolStats {
		return &RedisPoolStats{
			Hits:       100,
			Misses:     4,
			Timeouts:   1,
			TotalConns: 8,
			IdleConns:  6,
		}
	}); err != nil {
		t.Fatalf("RegisterRedisPoolStatsCollector failed: %v", err)
	}
	metrics.IncHTTPRateLimited("auth_password_setup")
	metrics.IncHTTPRateLimited("auth_password_setup")
	metrics.PaymentAnomaliesOpen.Set(3)
	metrics.BillingOrdersUncertain.Set(2)
	metrics.ObserveWSConnectionDelta(4)
	metrics.ObserveWSConnectionDelta(-1)
	metrics.SetAgentRunnerUp(false)
	metrics.SetStorageCapacityExceeded(true)

	promRec := httptest.NewRecorder()
	prom := gin.New()
	prom.GET("/metrics", MetricsHandler(metrics, ""))
	prom.ServeHTTP(promRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := promRec.Body.String()

	for _, want := range []string{
		`mfncanvas_db_pool_open_connections 12`,
		`mfncanvas_db_pool_in_use_connections 5`,
		`mfncanvas_db_pool_idle_connections 7`,
		`mfncanvas_db_pool_wait_count_total 3`,
		`mfncanvas_db_pool_wait_duration_seconds_total 0.25`,
		`mfncanvas_redis_pool_hits_total 100`,
		`mfncanvas_redis_pool_misses_total 4`,
		`mfncanvas_redis_pool_timeouts_total 1`,
		`mfncanvas_redis_pool_total_conns 8`,
		`mfncanvas_redis_pool_idle_conns 6`,
		`mfncanvas_http_rate_limited_total{rule="auth_password_setup"} 2`,
		`mfncanvas_payment_anomalies_open 3`,
		`mfncanvas_billing_orders_uncertain 2`,
		`mfncanvas_ws_active_connections 3`,
		`mfncanvas_agent_runner_up 0`,
		`mfncanvas_storage_capacity_exceeded 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/metrics output missing %q:\n%s", want, body)
		}
	}
}
