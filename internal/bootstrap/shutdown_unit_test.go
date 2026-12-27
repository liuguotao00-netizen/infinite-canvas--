package bootstrap

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/observability"
)

type shutdownUnitSpyCloser struct {
	mu       sync.Mutex
	delegate func(time.Duration)
}

func (s *shutdownUnitSpyCloser) Close(timeout time.Duration) {
	s.mu.Lock()
	delegate := s.delegate
	s.mu.Unlock()
	if delegate != nil {
		delegate(timeout)
	}
}

// TestDefaultShutdownBudgetsProportionalAndBounded 验证分段预算严格按 40% HTTP / 25% Agent / 35% Worker 切分且总和 <= timeoutSeconds。
func TestDefaultShutdownBudgetsProportionalAndBounded(t *testing.T) {
	def35 := defaultShutdownBudgets(35)
	if def35.HTTP != 14*time.Second || def35.Agent != 9*time.Second || def35.Worker != 12*time.Second {
		t.Fatalf("defaultShutdownBudgets(35) = %+v, want 14s/9s/12s", def35)
	}
	if sum := def35.HTTP + def35.Agent + def35.Worker; sum != 35*time.Second {
		t.Fatalf("defaultShutdownBudgets(35) sum = %v, want 35s", sum)
	}

	def60 := defaultShutdownBudgets(60)
	if def60.HTTP != 24*time.Second || def60.Agent != 15*time.Second || def60.Worker != 21*time.Second {
		t.Fatalf("defaultShutdownBudgets(60) = %+v, want 24s/15s/21s", def60)
	}
	if sum := def60.HTTP + def60.Agent + def60.Worker; sum != 60*time.Second {
		t.Fatalf("defaultShutdownBudgets(60) sum = %v, want 60s", sum)
	}

	for _, sec := range []int{1, 2, 3, 5, 10, 20, 35, 60, 120} {
		b := defaultShutdownBudgets(sec)
		if b.HTTP <= 0 || b.Agent <= 0 || b.Worker <= 0 {
			t.Fatalf("defaultShutdownBudgets(%d) has non-positive stage: %+v", sec, b)
		}
		if sum := b.HTTP + b.Agent + b.Worker; sum > time.Duration(sec)*time.Second {
			t.Fatalf("defaultShutdownBudgets(%d) sum=%v exceeds timeout %ds: %+v", sec, sum, sec, b)
		}
	}
}

// TestGracefulShutdownPreservesInFlightWritePOSTWhileClosingSSE 验证 RC-01 核心对抗场景：
// 1) 活跃 SSE + 慢普通写 POST 并发收到关停信号（SIGTERM 触发 gracefulShutdownWithBudgets）；
// 2) /readyz 立即返回 503；
// 3) SSE 通过独立 sseShutdownCh 在 1s 内体面退出；
// 4) 慢普通写 POST 的 r.Context() 不被提前取消，完整完成写入并返回 HTTP 200；
// 5) HTTP → Agent → Worker → finalize 顺序严格成立。
func TestGracefulShutdownPreservesInFlightWritePOSTWhileClosingSSE(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	health := observability.NewHealth(logger, nil)

	sseShutdownCh := make(chan struct{})
	sseConnected := make(chan struct{})
	sseExited := make(chan struct{})
	postEntered := make(chan struct{})
	postWriteCommitted := make(chan bool, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(sseConnected)
		select {
		case <-r.Context().Done():
		case <-sseShutdownCh:
		}
		close(sseExited)
	})
	mux.HandleFunc("/write", func(w http.ResponseWriter, r *http.Request) {
		close(postEntered)
		// 模拟耗时 200ms 的普通写请求：若服务器曾错误使用 BaseContext 取消，r.Context().Done() 会立刻触发导致写入中止。
		select {
		case <-r.Context().Done():
			postWriteCommitted <- false
			w.WriteHeader(http.StatusInternalServerError)
			return
		case <-time.After(200 * time.Millisecond):
			postWriteCommitted <- true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = srv.Serve(ln)
	}()

	client := &http.Client{}
	sseRespCh := make(chan *http.Response, 1)
	go func() {
		resp, reqErr := client.Get("http://" + ln.Addr().String() + "/events")
		if reqErr == nil && resp != nil {
			sseRespCh <- resp
		}
	}()
	type postOutcome struct {
		status int
		err    error
	}
	postResCh := make(chan postOutcome, 1)
	go func() {
		resp, reqErr := client.Post("http://"+ln.Addr().String()+"/write", "application/json", nil)
		if reqErr != nil {
			postResCh <- postOutcome{err: reqErr}
			return
		}
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		postResCh <- postOutcome{status: resp.StatusCode}
	}()
	<-sseConnected
	<-postEntered

	var order []string
	var orderMu sync.Mutex
	appendStep := func(step string) {
		orderMu.Lock()
		order = append(order, step)
		orderMu.Unlock()
	}

	lc := NewLifecycle(context.Background(), logger, nil)
	lc.GoWorker("shutdown-worker", func(ctx context.Context) error {
		<-ctx.Done()
		appendStep("worker_stop")
		return nil
	})
	spy := &shutdownUnitSpyCloser{
		delegate: func(budget time.Duration) {
			appendStep("agent_close")
		},
	}

	start := time.Now()
	budgets := shutdownBudgets{
		HTTP:   2 * time.Second,
		Agent:  500 * time.Millisecond,
		Worker: 500 * time.Millisecond,
	}
	shutdownErr := gracefulShutdownWithBudgets(srv, lc, spy, health, sseShutdownCh, budgets, logger, func() {
		appendStep("finalize")
	})
	if shutdownErr != nil {
		t.Fatalf("gracefulShutdownWithBudgets unexpected error: %v", shutdownErr)
	}

	// /readyz 必须立刻返回 503。
	readyEngine := gin.New()
	readyEngine.GET("/readyz", health.Readiness())
	readyRec := httptest.NewRecorder()
	readyEngine.ServeHTTP(readyRec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if readyRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz after shutdown = %d, want 503", readyRec.Code)
	}

	// SSE 长流必须在 1s 内体面退出。
	select {
	case <-sseExited:
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("SSE exited too slowly: %v", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("SSE handler did not exit via sseShutdownCh within 1s")
	}
	select {
	case resp := <-sseRespCh:
		_ = resp.Body.Close()
	default:
	}

	// 慢普通写 POST 必须完整提交写入并返回 200，绝不被误杀。
	committed := <-postWriteCommitted
	if !committed {
		t.Fatal("in-flight write POST r.Context() was canceled prematurely during shutdown")
	}
	postRes := <-postResCh
	if postRes.err != nil || postRes.status != http.StatusOK {
		t.Fatalf("in-flight write POST outcome = %+v, want HTTP 200", postRes)
	}

	orderMu.Lock()
	defer orderMu.Unlock()
	if len(order) != 3 || order[0] != "agent_close" || order[1] != "worker_stop" || order[2] != "finalize" {
		t.Fatalf("shutdown stage order = %v, want [agent_close worker_stop finalize]", order)
	}
	<-serveDone
}

// TestGracefulShutdownIndependentBudgetsOnStuckHandler 验证即使 HTTP 阶段因卡死请求超时，
// Agent 与 Worker 仍各自获得完整独立预算，且 SSE 通过 sseShutdownCh 立即退出。
func TestGracefulShutdownIndependentBudgetsOnStuckHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	health := observability.NewHealth(logger, nil)

	sseShutdownCh := make(chan struct{})
	sseConnected := make(chan struct{})
	sseExited := make(chan struct{})
	slowEntered := make(chan struct{})
	releaseSlow := make(chan struct{})
	defer close(releaseSlow)

	mux := http.NewServeMux()
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(sseConnected)
		select {
		case <-r.Context().Done():
		case <-sseShutdownCh:
		}
		close(sseExited)
	})
	mux.HandleFunc("/slow-stuck", func(w http.ResponseWriter, r *http.Request) {
		close(slowEntered)
		<-releaseSlow
		w.WriteHeader(http.StatusOK)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = srv.Serve(ln)
	}()

	client := &http.Client{}
	sseRespCh := make(chan *http.Response, 1)
	go func() {
		resp, reqErr := client.Get("http://" + ln.Addr().String() + "/events")
		if reqErr == nil && resp != nil {
			sseRespCh <- resp
		}
	}()
	go func() {
		resp, reqErr := client.Get("http://" + ln.Addr().String() + "/slow-stuck")
		if reqErr == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}()
	<-sseConnected
	<-slowEntered

	var order []string
	var orderMu sync.Mutex
	appendStep := func(step string) {
		orderMu.Lock()
		order = append(order, step)
		orderMu.Unlock()
	}

	lc := NewLifecycle(context.Background(), logger, nil)
	lc.GoWorker("slow-worker", func(ctx context.Context) error {
		<-ctx.Done()
		time.Sleep(40 * time.Millisecond)
		appendStep("worker_stop")
		return nil
	})
	spy := &shutdownUnitSpyCloser{
		delegate: func(budget time.Duration) {
			appendStep("agent_close")
			if budget != 120*time.Millisecond {
				t.Errorf("agent stage must receive full independent budget 120ms even after HTTP timeout, got %v", budget)
			}
			time.Sleep(20 * time.Millisecond)
		},
	}

	budgets := shutdownBudgets{
		HTTP:   80 * time.Millisecond,
		Agent:  120 * time.Millisecond,
		Worker: 150 * time.Millisecond,
	}
	shutdownErr := gracefulShutdownWithBudgets(srv, lc, spy, health, sseShutdownCh, budgets, logger, func() {
		appendStep("finalize")
	})

	// SSE 长流必须已被 sseShutdownCh 立刻唤醒退出。
	select {
	case <-sseExited:
	case <-time.After(time.Second):
		t.Fatal("SSE handler was not woken via sseShutdownCh during shutdown")
	}
	select {
	case resp := <-sseRespCh:
		_ = resp.Body.Close()
	default:
	}

	// HTTP 阶段因 /slow-stuck 超时返回错误，但 Agent 与 Worker 均独立获得完整预算并顺利退出！
	if shutdownErr == nil {
		t.Fatal("expected HTTP shutdown timeout error from stuck handler")
	}
	orderMu.Lock()
	defer orderMu.Unlock()
	if len(order) != 3 || order[0] != "agent_close" || order[1] != "worker_stop" || order[2] != "finalize" {
		t.Fatalf("shutdown stage order = %v, want [agent_close worker_stop finalize]", order)
	}
	_ = srv.Close()
	<-serveDone
}
