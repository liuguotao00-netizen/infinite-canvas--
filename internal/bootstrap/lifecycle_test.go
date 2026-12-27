package bootstrap

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mfncanvas/internal/platform/observability"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestLifecycleShutdownCancelsAndWaitsWorkers(t *testing.T) {
	ready := make(chan struct{})
	stopped := make(chan struct{})
	metrics := observability.NewMetrics()
	lifecycle := NewLifecycle(context.Background(), testLogger(), metrics)
	lifecycle.GoWorker("demo", func(ctx context.Context) error {
		close(ready)
		<-ctx.Done()
		close(stopped)
		return nil
	})
	<-ready
	if !lifecycle.WorkersReady() {
		t.Fatal("lifecycle should be ready after worker started")
	}
	if err := lifecycle.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown error = %v", err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("worker did not observe cancellation")
	}
	if lifecycle.ActiveWorkerCount() != 0 {
		t.Fatalf("active workers = %d", lifecycle.ActiveWorkerCount())
	}
	if lifecycle.WorkersReady() {
		t.Fatal("lifecycle should not be ready after shutdown")
	}
	if got := metrics.SampleValue("worker_tasks_total", map[string]string{"worker": "demo", "result": "ok"}); got != 1 {
		t.Fatalf("worker_tasks_total=%v want 1", got)
	}
	if got := metrics.SampleValue("worker_running", map[string]string{"worker": "demo"}); got != 0 {
		t.Fatalf("worker_running=%v want 0", got)
	}
}

func TestLifecycleUnexpectedExitMarksNotReady(t *testing.T) {
	lifecycle := NewLifecycle(context.Background(), testLogger(), observability.NewMetrics())
	exited := make(chan struct{})
	lifecycle.GoWorker("crasher", func(context.Context) error {
		close(exited)
		return nil
	})
	<-exited
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if !lifecycle.WorkersReady() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if lifecycle.WorkersReady() {
		t.Fatal("unexpected worker exit should make lifecycle not ready")
	}
	if err := lifecycle.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown error = %v", err)
	}
}

func TestLifecycleGoTaskDoesNotCountAsReadyWorker(t *testing.T) {
	var finished atomic.Bool
	lifecycle := NewLifecycle(context.Background(), testLogger(), nil)
	done := make(chan struct{})
	lifecycle.GoTask("one-shot", func(context.Context) error {
		finished.Store(true)
		close(done)
		return nil
	})
	<-done
	if !finished.Load() {
		t.Fatal("task did not finish")
	}
	if !lifecycle.WorkersReady() {
		t.Fatal("one-shot task exit must not make lifecycle not ready")
	}
	if lifecycle.ExpectedWorkerCount() != 0 {
		t.Fatalf("expected workers = %d", lifecycle.ExpectedWorkerCount())
	}
	if err := lifecycle.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown error = %v", err)
	}
}

func TestLifecycleShutdownTimeout(t *testing.T) {
	release := make(chan struct{})
	lifecycle := NewLifecycle(context.Background(), testLogger(), nil)
	lifecycle.GoWorker("stuck", func(context.Context) error {
		<-release
		return nil
	})
	awaitWorker := time.Now().Add(time.Second)
	for lifecycle.ExpectedWorkerCount() == 0 && time.Now().Before(awaitWorker) {
		time.Sleep(time.Millisecond)
	}
	err := lifecycle.Shutdown(20 * time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "超时") || !strings.Contains(err.Error(), "stuck") {
		t.Fatalf("Shutdown error should include stuck worker name: %v", err)
	}
	close(release)
	lifecycle.Wait()
}

// TestLifecycleConcurrentGoTaskShutdown 验证并发注册一次性任务与关停不产生竞态，
// 关停后的新任务被拒绝执行，且重复 Shutdown 在无活跃任务时立即成功而非误报超时。
func TestLifecycleConcurrentGoTaskShutdown(t *testing.T) {
	lifecycle := NewLifecycle(context.Background(), testLogger(), nil)
	var started atomic.Int32
	var finished atomic.Int32
	release := make(chan struct{})
	startedAll := make(chan struct{})
	go func() {
		for i := 0; i < 64; i++ {
			lifecycle.GoTask("parallel", func(ctx context.Context) error {
				started.Add(1)
				<-ctx.Done()
				<-release
				finished.Add(1)
				return nil
			})
		}
		close(startedAll)
	}()
	<-startedAll
	deadline := time.Now().Add(time.Second)
	for lifecycle.ActiveWorkerCount() < 0 || started.Load() < 64 {
		if time.Now().After(deadline) {
			break
		}
	}
	// 关停必须立即禁止新任务，且不因 WaitGroup Add/Wait 并发产生 panic。
	shutdownDone := make(chan error, 2)
	go func() { shutdownDone <- lifecycle.Shutdown(time.Second) }()
	go func() { shutdownDone <- lifecycle.Shutdown(time.Second) }()
	time.Sleep(10 * time.Millisecond)
	var rejected atomic.Int32
	lifecycle.GoTask("after-shutdown", func(context.Context) error {
		rejected.Add(1)
		return nil
	})
	close(release)
	for i := 0; i < 2; i++ {
		select {
		case err := <-shutdownDone:
			if err != nil {
				t.Fatalf("Shutdown error = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Shutdown blocked")
		}
	}
	if rejected.Load() != 0 {
		t.Fatal("task registered after shutdown must not run")
	}
	if finished.Load() != started.Load() {
		t.Fatalf("tasks started=%d finished=%d", started.Load(), finished.Load())
	}
	// 无活跃任务时重复关停不能误判为超时。
	if err := lifecycle.Shutdown(1 * time.Nanosecond); err != nil {
		t.Fatalf("idle shutdown error = %v", err)
	}
}

// TestLifecycleGoWorkerPanicRecoversRestartsAndIncrementsMetric 验证 GoWorker 遇 panic 时
// 捕获恢复、递增指标并按退避重启直至 ctx.Done()，且退避期间关停能立即响应。
func TestLifecycleGoWorkerPanicRecoversRestartsAndIncrementsMetric(t *testing.T) {
	metrics := observability.NewMetrics()
	lifecycle := NewLifecycle(context.Background(), testLogger(), metrics)
	lifecycle.panicBackoff = 15 * time.Millisecond

	var attempts atomic.Int32
	restarted := make(chan struct{})
	lifecycle.GoWorker("flaky", func(ctx context.Context) error {
		n := attempts.Add(1)
		if n == 1 {
			panic("worker boom")
		}
		if n == 2 {
			close(restarted)
		}
		<-ctx.Done()
		return nil
	})

	select {
	case <-restarted:
	case <-time.After(time.Second):
		t.Fatalf("worker did not restart after panic, attempts=%d", attempts.Load())
	}
	if !lifecycle.WorkersReady() {
		t.Fatal("restarted worker should keep lifecycle ready")
	}
	if err := lifecycle.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown after worker panic restart failed: %v", err)
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "lifecycle_worker"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{lifecycle_worker} = %v, want 1", got)
	}
	if got := metrics.SampleValue("worker_tasks_total", map[string]string{"worker": "flaky", "result": "panic"}); got != 1 {
		t.Fatalf("worker_tasks_total{flaky,panic} = %v, want 1", got)
	}
	if got := metrics.SampleValue("worker_tasks_total", map[string]string{"worker": "flaky", "result": "ok"}); got != 1 {
		t.Fatalf("worker_tasks_total{flaky,ok} = %v, want 1", got)
	}

	// 验证退避等待期间收到 Shutdown 时立即退出，不阻塞满退避时间。
	lifecycle2 := NewLifecycle(context.Background(), testLogger(), observability.NewMetrics())
	lifecycle2.panicBackoff = 10 * time.Second
	panickedOnce := make(chan struct{})
	lifecycle2.GoWorker("backoff-cancel", func(context.Context) error {
		select {
		case <-panickedOnce:
		default:
			close(panickedOnce)
		}
		panic("always panics")
	})
	<-panickedOnce
	time.Sleep(15 * time.Millisecond)
	start := time.Now()
	if err := lifecycle2.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown during panic backoff failed: %v", err)
	}
	if time.Since(start) >= time.Second {
		t.Fatalf("Shutdown waited for panic backoff instead of cancelling immediately")
	}
}

// TestLifecycleGoTaskPanicRecoversAndIncrementsMetric 验证 GoTask panic 时不崩溃、
// 正常释放活跃计数不阻塞 Shutdown，并递增 panic 指标。
func TestLifecycleGoTaskPanicRecoversAndIncrementsMetric(t *testing.T) {
	metrics := observability.NewMetrics()
	lifecycle := NewLifecycle(context.Background(), testLogger(), metrics)
	lifecycle.GoTask("panicking-task", func(context.Context) error {
		panic("one-shot task boom")
	})
	lifecycle.Wait()
	if !lifecycle.WorkersReady() {
		t.Fatal("one-shot task panic must not mark workers unready")
	}
	if err := lifecycle.Shutdown(time.Second); err != nil {
		t.Fatalf("Shutdown after panicking GoTask failed: %v", err)
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "lifecycle_task"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{lifecycle_task} = %v, want 1", got)
	}
	if got := metrics.SampleValue("worker_tasks_total", map[string]string{"worker": "panicking-task", "result": "panic"}); got != 1 {
		t.Fatalf("worker_tasks_total{panicking-task,panic} = %v, want 1", got)
	}
}
