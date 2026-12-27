package observability

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestRecoverGoroutineCapturesPanicLogsRedactedStackAndIncrementsMetric(t *testing.T) {
	var buf bytes.Buffer
	prevLogger := slog.Default()
	prevMetrics := defaultMetrics.Load()
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
		defaultMetrics.Store(prevMetrics)
	})

	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	metrics := NewMetrics()

	var captured any
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer RecoverGoroutine("generation_runtime", func(recovered any) {
			captured = recovered
		})
		panic("boom postgres://user:topsecret@db:5432/app Authorization: Bearer tok_12345")
	}()
	<-done

	if captured == nil {
		t.Fatal("onPanic was not called")
	}
	logOutput := buf.String()
	if !strings.Contains(logOutput, "goroutine panic recovered") ||
		!strings.Contains(logOutput, `"component":"generation_runtime"`) ||
		!strings.Contains(logOutput, `"stack":`) {
		t.Fatalf("unexpected panic log: %s", logOutput)
	}
	if strings.Contains(logOutput, "topsecret") || strings.Contains(logOutput, "tok_12345") {
		t.Fatalf("panic log leaked sensitive value: %s", logOutput)
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "generation_runtime"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{generation_runtime} = %v, want 1", got)
	}

	// 非白名单组件名必须归一到 "other"，防止高基数标签污染 Prometheus。
	doneOther := make(chan struct{})
	go func() {
		defer close(doneOther)
		defer RecoverGoroutine("dynamic-tenant-12345", nil)
		panic("unlisted component panic")
	}()
	<-doneOther

	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "other"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{other} = %v, want 1", got)
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "dynamic-tenant-12345"}); got != 0 {
		t.Fatalf("unlisted component should not appear as raw label, got %v", got)
	}
}
