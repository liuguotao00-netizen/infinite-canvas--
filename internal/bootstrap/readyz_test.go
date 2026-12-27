package bootstrap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

func TestCachedReadyCheckCachesSuccessAndRetriesFailure(t *testing.T) {
	var calls atomic.Int32
	shouldFail := atomic.Bool{}
	shouldFail.Store(true)

	check := newCachedReadyCheck(100*time.Millisecond, func(context.Context) error {
		calls.Add(1)
		if shouldFail.Load() {
			return errors.New("not ready")
		}
		return nil
	})

	// 失败不缓存：连续两次失败都应穿透重查。
	if err := check(context.Background()); err == nil {
		t.Fatal("expected first call error")
	}
	if err := check(context.Background()); err == nil {
		t.Fatal("expected second call error")
	}
	if calls.Load() != 2 {
		t.Fatalf("failed calls = %d, want 2", calls.Load())
	}

	// 恢复成功后短时缓存命中：TTL 内不重复调用底层检查。
	shouldFail.Store(false)
	if err := check(context.Background()); err != nil {
		t.Fatalf("recovered call error: %v", err)
	}
	if err := check(context.Background()); err != nil {
		t.Fatalf("cached call error: %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls after cached hit = %d, want 3", calls.Load())
	}

	// 超过 TTL 后重新探测。
	time.Sleep(120 * time.Millisecond)
	if err := check(context.Background()); err != nil {
		t.Fatalf("post-ttl call error: %v", err)
	}
	if calls.Load() != 4 {
		t.Fatalf("calls after ttl expiry = %d, want 4", calls.Load())
	}
}

func TestCheckLocalStorageWritable(t *testing.T) {
	dir := t.TempDir()
	if err := checkLocalStorageWritable(dir); err != nil {
		t.Fatalf("writable temp dir failed: %v", err)
	}

	// 将路径指向普通文件而非目录，必定无法创建目录或写入探测文件。
	filePath := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkLocalStorageWritable(filePath); err == nil {
		t.Fatal("file path must fail storage writable probe")
	}
}

type stubAgentRunnerHealthChecker struct {
	fail atomic.Bool
}

func (s *stubAgentRunnerHealthChecker) CheckHealth(context.Context) error {
	if s.fail.Load() {
		return errors.New("agent runner connection refused")
	}
	return nil
}

func TestReadyzDecoupledFromAgentRunnerAndBackgroundProbeDegrades(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics := observability.NewMetrics()
	checker := &stubAgentRunnerHealthChecker{}
	checker.fail.Store(true)

	// /readyz 仅挂载主站核心依赖（不含 agent_runner）：即使 agent_runner 故障，主站 /readyz 仍返回 200。
	health := observability.NewHealth(logger, metrics,
		observability.ReadyCheck{Name: "database", Fn: func(context.Context) error { return nil }},
		observability.ReadyCheck{Name: "redis", Fn: func(context.Context) error { return nil }},
	)
	monitor := newAgentRunnerHealthMonitor(checker, "http://agent-runner:8081", metrics, logger)
	monitor.interval = 20 * time.Millisecond
	monitor.probeTimeout = 200 * time.Millisecond

	// 首次探活失败：更新原子状态为不健康、mfncanvas_agent_runner_up=0、Agent 入口快速降级 503。
	if monitor.ProbeOnce(context.Background()) {
		t.Fatal("expected probe failure when agent_runner is down")
	}
	if monitor.Healthy() {
		t.Fatal("monitor.Healthy() should be false after failed probe")
	}
	if got := metrics.SampleValue("mfncanvas_agent_runner_up", nil); got != 0 {
		t.Fatalf("mfncanvas_agent_runner_up = %v, want 0", got)
	}
	err := monitor.CheckReady()
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusServiceUnavailable || appErr.Reason != kernel.ReasonUnavailable {
		t.Fatalf("CheckReady error = %v, want 503 unavailable", err)
	}

	// 与此同时，主站 /readyz 必须保持 200 OK，绝不因 agent_runner 瞬断摘流整个主站。
	engine := gin.New()
	engine.GET("/readyz", health.Readiness())
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/readyz status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// 启动受 lifecycle 托管的后台探活协程并在 runner 恢复后自动切回健康。
	lc := NewLifecycle(context.Background(), logger, metrics)
	lc.GoWorker("agent-runner-health", monitor.Run)
	checker.fail.Store(false)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if monitor.Healthy() && metrics.SampleValue("mfncanvas_agent_runner_up", nil) == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !monitor.Healthy() || monitor.CheckReady() != nil || metrics.SampleValue("mfncanvas_agent_runner_up", nil) != 1 {
		t.Fatalf("agent runner health failed to recover: healthy=%v up=%v err=%v",
			monitor.Healthy(), metrics.SampleValue("mfncanvas_agent_runner_up", nil), monitor.CheckReady())
	}
	if err := lc.Shutdown(time.Second); err != nil {
		t.Fatalf("lifecycle shutdown: %v", err)
	}
}

func TestBusinessMetricsRefresherUpdatesGauges(t *testing.T) {
	metrics := observability.NewMetrics()
	refresher := &businessMetricsRefresher{
		metrics: metrics,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		countOpenPaid: func(context.Context) (int64, error) {
			return 7, nil
		},
		countUncert: func(context.Context) (int64, error) {
			return 4, nil
		},
		storageOver: func(context.Context) (bool, error) {
			return true, nil
		},
	}
	refresher.RefreshOnce(context.Background())
	if got := metrics.SampleValue("mfncanvas_payment_anomalies_open", nil); got != 7 {
		t.Fatalf("mfncanvas_payment_anomalies_open = %v, want 7", got)
	}
	if got := metrics.SampleValue("mfncanvas_billing_orders_uncertain", nil); got != 4 {
		t.Fatalf("mfncanvas_billing_orders_uncertain = %v, want 4", got)
	}
	if got := metrics.SampleValue("mfncanvas_storage_capacity_exceeded", nil); got != 1 {
		t.Fatalf("mfncanvas_storage_capacity_exceeded = %v, want 1", got)
	}
}
