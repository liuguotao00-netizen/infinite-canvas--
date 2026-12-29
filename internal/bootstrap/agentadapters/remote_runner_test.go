package agentadapters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/modules/agent/runtime"
)

const testRunnerToken = "0123456789abcdef0123456789abcdef"

func TestRemoteRunnerStreamsNDJSONAndAuth(t *testing.T) {
	var gotAuth string
	var gotReq runtime.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/runs" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotReq)
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, `{"type":"ready"}`)
		fmt.Fprintln(w, `{"type":"settled"}`)
	}))
	defer server.Close()

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	sess, err := runner.StartSession(context.Background(), runtime.Request{
		ProtocolVersion: 1,
		RunID:           "run-remote-1",
		BridgeURL:       "http://app:45678",
		BearerToken:     "bridge-secret",
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	var types []string
	for line := range sess.Events() {
		types = append(types, line.Type)
	}
	if err := sess.Wait(); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if gotAuth != "Bearer "+testRunnerToken {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotReq.RunID != "run-remote-1" || gotReq.BridgeURL != "http://app:45678" {
		t.Fatalf("gotReq = %+v", gotReq)
	}
	if len(types) != 2 || types[0] != "ready" || types[1] != "settled" {
		t.Fatalf("types = %v, want [ready settled]", types)
	}
	if _, exists := runner.ActiveSession("run-remote-1"); exists {
		t.Fatal("session should be removed from active map after exit")
	}
}

func TestRemoteRunnerPropagatesHTTP429AndDoesNotFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"error":"Agent queue is full"}`)
	}))
	defer server.Close()

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	_, err := runner.StartSession(context.Background(), runtime.Request{RunID: "run-429"})
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want HTTP 429 error", err)
	}
	if _, exists := runner.ActiveSession("run-429"); exists {
		t.Fatal("failed session must not remain in active map")
	}
}

func TestRemoteRunnerCancelAbortsInflightStream(t *testing.T) {
	aborted := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/runs" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, `{"type":"ready"}`)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
		aborted <- struct{}{}
	}))
	defer server.Close()

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	sess, err := runner.StartSession(context.Background(), runtime.Request{RunID: "run-cancel"})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	first := <-sess.Events()
	if first.Type != "ready" {
		t.Fatalf("first event = %+v", first)
	}
	sess.Cancel()
	select {
	case <-aborted:
	case <-time.After(2 * time.Second):
		t.Fatal("remote handler did not observe request cancel")
	}
	_ = sess.Wait()
}

func TestRemoteRunnerCancelGracefullyDrainsTrailingSnapshot(t *testing.T) {
	cancelSignal := make(chan struct{}, 1)
	var cancelAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs":
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(http.StatusOK)
			fmt.Fprintln(w, `{"type":"ready"}`)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-cancelSignal:
				// 模拟远端 agent-runner 对子进程发 SIGTERM 后继续把末行快照与错误刷到原流至 EOF。
				fmt.Fprintln(w, `{"type":"session_snapshot","sessionJsonl":"trailing-snapshot-data"}`)
				fmt.Fprintln(w, `{"type":"runtime_error","code":"cancelled","message":"graceful"}`)
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			case <-r.Context().Done():
			}
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/run-graceful/cancel":
			cancelAuth = r.Header.Get("Authorization")
			select {
			case cancelSignal <- struct{}{}:
			default:
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true,"cancelled":true,"runId":"run-graceful"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	sess, err := runner.StartSession(context.Background(), runtime.Request{RunID: "run-graceful"})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	first := <-sess.Events()
	if first.Type != "ready" {
		t.Fatalf("first event = %+v", first)
	}

	sess.Cancel()
	var trailing []runtime.NDJSONLine
	for line := range sess.Events() {
		trailing = append(trailing, line)
	}
	if err := sess.Wait(); err != nil {
		t.Fatalf("Wait returned error after graceful cancel: %v", err)
	}
	if cancelAuth != "Bearer "+testRunnerToken {
		t.Fatalf("cancel Authorization = %q", cancelAuth)
	}
	if len(trailing) != 2 || trailing[0].Type != "session_snapshot" || trailing[0].SessionJSONL != "trailing-snapshot-data" || trailing[1].Type != "runtime_error" {
		t.Fatalf("expected trailing snapshot & runtime_error preserved, got %+v", trailing)
	}
}

func TestRemoteRunnerCancelEscalatesAfterGraceTimeout(t *testing.T) {
	aborted := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs":
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(http.StatusOK)
			fmt.Fprintln(w, `{"type":"ready"}`)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
			aborted <- struct{}{}
		case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/run-stuck/cancel":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true,"cancelled":true,"runId":"run-stuck"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	runner.cancelGrace = 150 * time.Millisecond
	sess, err := runner.StartSession(context.Background(), runtime.Request{RunID: "run-stuck"})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	<-sess.Events()

	started := time.Now()
	sess.Cancel()
	select {
	case <-aborted:
	case <-time.After(2 * time.Second):
		t.Fatal("stuck remote stream was not aborted after cancel grace")
	}
	if elapsed := time.Since(started); elapsed < 100*time.Millisecond {
		t.Fatalf("escalated too early: %v", elapsed)
	}
	for range sess.Events() {
	}
	_ = sess.Wait()
}

func TestRemoteRunnerCheckHealth(t *testing.T) {
	healthy := true
	statusCode := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		fmt.Fprintf(w, `{"ok":%t}`, healthy)
	}))
	defer server.Close()

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	if err := runner.CheckHealth(context.Background()); err != nil {
		t.Fatalf("healthy runner CheckHealth failed: %v", err)
	}

	healthy = false
	if err := runner.CheckHealth(context.Background()); err == nil {
		t.Fatal("runner returning ok=false must fail CheckHealth")
	}

	statusCode = http.StatusServiceUnavailable
	if err := runner.CheckHealth(context.Background()); err == nil {
		t.Fatal("runner returning 503 must fail CheckHealth")
	}
}

// TestRemoteRunnerCancelRunRemoteLocalAndCrossInstance 验证 RemoteRunner 跨实例立即取消能力：
//  1. 本机命中 active[runID] 时立即触发优雅取消；
//  2. 实例 B 本机未命中时通过 Redis 广播 platformredis.Key("agent", "cancel", "v1") 唤醒实例 A 的 RunCancelListener 立即取消；
//  3. 未配置 Redis 时保底直接向 agent-runner 发送 POST /v1/runs/<runID>/cancel 优雅取消请求。
func TestRemoteRunnerCancelRunRemoteLocalAndCrossInstance(t *testing.T) {
	t.Run("cross-instance cancel via redis broadcast wakes owning instance", func(t *testing.T) {
		mr := miniredis.RunT(t)
		redisA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		redisB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		t.Cleanup(func() {
			_ = redisA.Close()
			_ = redisB.Close()
		})

		cancelSignal := make(chan struct{}, 2)
		var cancelHTTPCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/runs":
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.WriteHeader(http.StatusOK)
				fmt.Fprintln(w, `{"type":"ready"}`)
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				select {
				case <-cancelSignal:
					fmt.Fprintln(w, `{"type":"session_snapshot","sessionJsonl":"xinst-snapshot"}`)
					if f, ok := w.(http.Flusher); ok {
						f.Flush()
					}
				case <-r.Context().Done():
				}
			case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/run-xinst-1/cancel":
				cancelHTTPCalls.Add(1)
				select {
				case cancelSignal <- struct{}{}:
				default:
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"ok":true,"cancelled":true,"runId":"run-xinst-1"}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		runnerA := NewRemoteRunner(server.URL, testRunnerToken, nil)
		listenerCtx, stopListener := context.WithCancel(context.Background())
		listenerDone := make(chan error, 1)
		go func() {
			listenerDone <- runnerA.RunCancelListener(listenerCtx, redisA)
		}()
		t.Cleanup(func() {
			stopListener()
			<-listenerDone
		})

		// 等待实例 A 取消监听就绪。
		cancelCh := agentCancelChannel()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && mr.PubSubNumSub(cancelCh)[cancelCh] == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		if mr.PubSubNumSub(cancelCh)[cancelCh] == 0 {
			t.Fatal("runnerA RunCancelListener did not subscribe to cancel channel")
		}

		sessA, err := runnerA.StartSession(context.Background(), runtime.Request{RunID: "run-xinst-1"})
		if err != nil {
			t.Fatalf("runnerA.StartSession failed: %v", err)
		}
		if first := <-sessA.Events(); first.Type != "ready" {
			t.Fatalf("first event = %+v, want ready", first)
		}

		// 实例 B 无本地会话，通过 CancelRunRemote 发布 Redis 取消广播并保底调远端 cancel。
		runnerB := NewRemoteRunner(server.URL, testRunnerToken, nil).WithRedis(redisB)
		if !runnerB.CancelRunRemote("run-xinst-1") {
			t.Fatal("runnerB.CancelRunRemote returned false, want true")
		}

		var gotSnapshot bool
		doneCh := make(chan struct{})
		go func() {
			for line := range sessA.Events() {
				if line.Type == "session_snapshot" && line.SessionJSONL == "xinst-snapshot" {
					gotSnapshot = true
				}
			}
			close(doneCh)
		}()
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("runnerA session did not finish after cross-instance cancel")
		}
		if err := sessA.Wait(); err != nil {
			t.Fatalf("sessA.Wait failed: %v", err)
		}
		if !gotSnapshot {
			t.Fatal("expected graceful trailing snapshot preserved on cross-instance cancel")
		}
		if cancelHTTPCalls.Load() == 0 {
			t.Fatal("expected at least one graceful cancel HTTP call to agent-runner")
		}
	})

	t.Run("local hit and fallback direct remote cancel without redis", func(t *testing.T) {
		var fallbackAuth string
		var fallbackCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/runs":
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.WriteHeader(http.StatusOK)
				fmt.Fprintln(w, `{"type":"ready"}`)
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				<-r.Context().Done()
			case r.Method == http.MethodPost && r.URL.Path == "/v1/runs/run-fallback-1/cancel":
				fallbackAuth = r.Header.Get("Authorization")
				fallbackCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"ok":true,"cancelled":true,"runId":"run-fallback-1"}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
		// 1) 未配置 Redis 且本机未命中：保底直接请求 agent-runner /v1/runs/<id>/cancel。
		if !runner.CancelRunRemote("run-fallback-1") {
			t.Fatal("fallback direct remote cancel should return true")
		}
		if fallbackCalls.Load() != 1 || fallbackAuth != "Bearer "+testRunnerToken {
			t.Fatalf("unexpected fallback cancel call: calls=%d auth=%q", fallbackCalls.Load(), fallbackAuth)
		}

		// 2) 本机命中 active[runID]：直接取消本机流并返回 true。
		sess, err := runner.StartSession(context.Background(), runtime.Request{RunID: "run-local-hit"})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		<-sess.Events()
		if !runner.CancelRunRemote("run-local-hit") {
			t.Fatal("local hit CancelRunRemote should return true")
		}
		for range sess.Events() {
		}
		_ = sess.Wait()
	})
}

func TestRemoteRunnerStartingSplitTrimAndCancelBeforeHTTP200(t *testing.T) {
	inHandler := make(chan struct{}, 1)
	releaseHandler := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/runs" {
			http.NotFound(w, r)
			return
		}
		select {
		case inHandler <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-releaseHandler:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	defer close(releaseHandler)

	runner := NewRemoteRunner(server.URL, testRunnerToken, nil)
	errCh := make(chan error, 1)
	go func() {
		_, err := runner.StartSession(context.Background(), runtime.Request{RunID: "  run-starting-1  "})
		errCh <- err
	}()
	select {
	case <-inHandler:
	case <-time.After(2 * time.Second):
		t.Fatal("handler never received starting request")
	}

	// 建连未返回 HTTP 200 前，绝不挂载 active。
	if _, exists := runner.ActiveSession("run-starting-1"); exists {
		t.Fatal("starting session must not appear in active map before HTTP 200")
	}
	// CancelRunRemote 命中 starting 并立即中止在途建连。
	if !runner.CancelRunRemote(" run-starting-1 ") {
		t.Fatal("CancelRunRemote should cancel in-flight starting session")
	}
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected StartSession error after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("StartSession did not unblock after CancelRunRemote")
	}
	runner.mu.Lock()
	startingCount := len(runner.starting)
	activeCount := len(runner.active)
	runner.mu.Unlock()
	if startingCount != 0 || activeCount != 0 {
		t.Fatalf("leaked runner state: starting=%d active=%d", startingCount, activeCount)
	}
}
