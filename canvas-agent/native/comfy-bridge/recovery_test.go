package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestRecoveryStore(t *testing.T) *recoveryStore {
	t.Helper()
	root := t.TempDir()
	store := &recoveryStore{
		jobsDir:    filepath.Join(root, "jobs"),
		outboxDir:  filepath.Join(root, "outbox"),
		outputsDir: filepath.Join(root, "outputs"),
	}
	for _, directory := range []string{store.jobsDir, store.outboxDir, store.outputsDir} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func newTestBridgeServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/bridge/comfy/lease":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"accepted": true, "leaseExpiresAt": time.Now().Add(2 * time.Minute)},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func loadTestOutbox(t *testing.T, store *recoveryStore, requestID string) outboxItem {
	t.Helper()
	store.mu.Lock()
	defer store.mu.Unlock()
	item, err := store.loadOutboxLocked(requestID)
	if err != nil {
		t.Fatalf("load outbox: %v", err)
	}
	return item
}

func interruptedSubmitRequest() bridgeRequest {
	return bridgeRequest{
		ID:             "req-interrupted-submit",
		Kind:           "image",
		TaskID:         "task-interrupted",
		BridgeID:       "bridge-1",
		Payload:        jsonMap{"mode": "image"},
		LeaseToken:     "lease-1",
		LeaseExpiresAt: time.Now().Add(time.Minute),
		Checkpoint:     jsonMap{"state": "submitting"},
	}
}

// P0-6 缺口：checkpoint=submitting 且无 prompt_id 恢复时，按幂等键查询 ComfyUI 未命中，
// 不得换键重发 /prompt；必须回传 failed + dispatch=unknown，让服务端转待核对而非自动退款。
func TestRecoveryInterruptedSubmitUnknownDoesNotResubmit(t *testing.T) {
	var promptRequests, queueRequests, historyRequests atomic.Int32
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/prompt":
			promptRequests.Add(1)
			http.Error(w, `{"error":"unexpected resubmit"}`, http.StatusInternalServerError)
		case "/queue":
			queueRequests.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"queue_running": []any{}, "queue_pending": []any{}})
		case "/history":
			historyRequests.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer comfy.Close()
	store := newTestRecoveryStore(t)
	options := bridgeOptions{Server: newTestBridgeServer(t).URL, Token: "token", Comfy: comfy.URL}
	request := interruptedSubmitRequest()

	executeDurableRequest(context.Background(), options, store, request)

	if promptRequests.Load() != 0 {
		t.Fatalf("interrupted submit must not resubmit /prompt, requests=%d", promptRequests.Load())
	}
	if queueRequests.Load() == 0 || historyRequests.Load() == 0 {
		t.Fatalf("recovery must query ComfyUI queue and history by idempotency key, queue=%d history=%d", queueRequests.Load(), historyRequests.Load())
	}
	item := loadTestOutbox(t, store, request.ID)
	if stringValue(item.Body["status"]) != "failed" {
		t.Fatalf("outbox status=%v, want failed", item.Body["status"])
	}
	if stringValue(item.Body["dispatch"]) != bridgeDispatchUnknown {
		t.Fatalf("outbox dispatch=%v, want %s", item.Body["dispatch"], bridgeDispatchUnknown)
	}
	if errText := stringValue(item.Body["error"]); !strings.Contains(errText, "未自动重发") || !strings.Contains(errText, "待核对") {
		t.Fatalf("outbox error=%q, want unknown submission message", errText)
	}
}

// 查询确认结果后的收敛：中断提交在 ComfyUI history 中按原幂等键可查到，不重复 /prompt，直接回传 succeeded。
func TestRecoveryInterruptedSubmitConfirmedByHistoryConverges(t *testing.T) {
	const promptID = "comfy-prompt-recovered-1"
	request := interruptedSubmitRequest()
	entry := jsonMap{
		"prompt": []any{
			float64(1), promptID, jsonMap{},
			jsonMap{"client_id": request.ID, "mfncanvas_request_id": request.ID},
			jsonMap{},
		},
		"outputs": jsonMap{
			"9": jsonMap{"images": []any{jsonMap{"filename": "recovered.png", "subfolder": "", "type": "output"}}},
		},
		"status": jsonMap{"status_str": "success", "completed": true},
	}
	var promptRequests atomic.Int32
	comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/prompt":
			promptRequests.Add(1)
			http.Error(w, `{"error":"unexpected resubmit"}`, http.StatusInternalServerError)
		case r.URL.Path == "/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{"queue_running": []any{}, "queue_pending": []any{}})
		case r.URL.Path == "/history":
			_ = json.NewEncoder(w).Encode(map[string]any{promptID: entry})
		case r.URL.Path == "/history/"+promptID:
			_ = json.NewEncoder(w).Encode(map[string]any{promptID: entry})
		default:
			http.NotFound(w, r)
		}
	}))
	defer comfy.Close()
	store := newTestRecoveryStore(t)
	options := bridgeOptions{Server: newTestBridgeServer(t).URL, Token: "token", Comfy: comfy.URL}

	executeDurableRequest(context.Background(), options, store, request)

	if promptRequests.Load() != 0 {
		t.Fatalf("confirmed recovery must not resubmit /prompt, requests=%d", promptRequests.Load())
	}
	item := loadTestOutbox(t, store, request.ID)
	if stringValue(item.Body["status"]) != "succeeded" {
		t.Fatalf("outbox status=%v error=%v, want succeeded", item.Body["status"], item.Body["error"])
	}
	if stringValue(item.Body["dispatch"]) != "" {
		t.Fatalf("succeeded result must not carry dispatch unknown: %v", item.Body["dispatch"])
	}
	result, _ := mapValue(item.Body["result"])
	if stringValue(result["mode"]) != "image" {
		t.Fatalf("result=%#v, want image result", result)
	}
}

// 提交时 HTTP 5xx（可能已受理）回传 failed+dispatch=unknown；明确 4xx 业务拒绝才是不带 unknown 的确认失败。
func TestSubmitPromptUnknownVsConfirmedRejection(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		wantDispatch string
	}{
		{"500 结果未知", http.StatusInternalServerError, bridgeDispatchUnknown},
		{"429 结果未知", http.StatusTooManyRequests, bridgeDispatchUnknown},
		{"400 明确拒绝", http.StatusBadRequest, bridgeDispatchRejected},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var promptRequests atomic.Int32
			comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/prompt":
					promptRequests.Add(1)
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(`{"error":"submit failure"}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer comfy.Close()
			store := newTestRecoveryStore(t)
			options := bridgeOptions{Server: newTestBridgeServer(t).URL, Token: "token", Comfy: comfy.URL}
			request := bridgeRequest{
				ID:             "req-submit-" + string(rune('a'+tc.status)),
				Kind:           "image",
				TaskID:         "task-submit",
				BridgeID:       "bridge-1",
				Payload:        jsonMap{"mode": "image", "workflowJson": jsonMap{"1": jsonMap{"class_type": "Test", "inputs": jsonMap{}}}},
				LeaseToken:     "lease-1",
				LeaseExpiresAt: time.Now().Add(time.Minute),
			}

			executeDurableRequest(context.Background(), options, store, request)

			if promptRequests.Load() != 1 {
				t.Fatalf("prompt requests=%d, want exactly 1 (no retry)", promptRequests.Load())
			}
			item := loadTestOutbox(t, store, request.ID)
			if stringValue(item.Body["status"]) != "failed" {
				t.Fatalf("status=%v, want failed", item.Body["status"])
			}
			if got := stringValue(item.Body["dispatch"]); got != tc.wantDispatch {
				t.Fatalf("dispatch=%q, want %q", got, tc.wantDispatch)
			}
		})
	}
}

// W0.5-01 回归：已获得 promptID 后空输出或拉取产物报错时，必须带 dispatch=unknown（不得留空导致静默退款）；
// ComfyUI 明确返回 status=error 时带 dispatch=upstream_failed。
func TestSubmittedHistoryPostErrorsSetExplicitDispatch(t *testing.T) {
	t.Run("explicit-comfy-error-marks-upstream-failed", func(t *testing.T) {
		comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/prompt":
				_ = json.NewEncoder(w).Encode(map[string]any{"prompt_id": "p-err-1"})
			case strings.HasPrefix(r.URL.Path, "/history/"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"p-err-1": map[string]any{
						"status":  map[string]any{"status_str": "error", "completed": true, "messages": "node failed"},
						"outputs": map[string]any{},
					},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer comfy.Close()
		store := newTestRecoveryStore(t)
		options := bridgeOptions{Server: newTestBridgeServer(t).URL, Token: "token", Comfy: comfy.URL}
		req := bridgeRequest{
			ID: "req-up-err", Kind: "image", TaskID: "task-up-err", BridgeID: "bridge-1",
			Payload:        jsonMap{"mode": "image", "workflowJson": jsonMap{"1": jsonMap{"class_type": "Test", "inputs": jsonMap{}}}},
			LeaseToken:     "lease-1",
			LeaseExpiresAt: time.Now().Add(time.Minute),
		}
		executeDurableRequest(context.Background(), options, store, req)
		item := loadTestOutbox(t, store, req.ID)
		if got := stringValue(item.Body["dispatch"]); got != bridgeDispatchUpstreamFailed {
			t.Fatalf("dispatch=%q, want %q", got, bridgeDispatchUpstreamFailed)
		}
	})

	t.Run("submitted-completed-empty-outputs-marks-unknown", func(t *testing.T) {
		prevInterval := comfyHistoryPollInterval
		comfyHistoryPollInterval = time.Millisecond
		t.Cleanup(func() { comfyHistoryPollInterval = prevInterval })

		comfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/prompt":
				_ = json.NewEncoder(w).Encode(map[string]any{"prompt_id": "p-empty-1"})
			case strings.HasPrefix(r.URL.Path, "/history/"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"p-empty-1": map[string]any{
						"status":  map[string]any{"status_str": "success", "completed": true},
						"outputs": map[string]any{},
					},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer comfy.Close()
		store := newTestRecoveryStore(t)
		options := bridgeOptions{Server: newTestBridgeServer(t).URL, Token: "token", Comfy: comfy.URL}
		req := bridgeRequest{
			ID: "req-empty-out", Kind: "image", TaskID: "task-empty-out", BridgeID: "bridge-1",
			Payload:        jsonMap{"mode": "image", "workflowJson": jsonMap{"1": jsonMap{"class_type": "Test", "inputs": jsonMap{}}}},
			LeaseToken:     "lease-1",
			LeaseExpiresAt: time.Now().Add(time.Minute),
		}
		executeDurableRequest(context.Background(), options, store, req)
		item := loadTestOutbox(t, store, req.ID)
		if stringValue(item.Body["status"]) != "failed" {
			t.Fatalf("status=%v, want failed", item.Body["status"])
		}
		if got := stringValue(item.Body["dispatch"]); got != bridgeDispatchUnknown {
			t.Fatalf("dispatch=%q, want %q (never blank after promptID)", got, bridgeDispatchUnknown)
		}
	})
}

func TestRecoveryStoreCleanupOutputsAndRejectedOutbox(t *testing.T) {
	store := newTestRecoveryStore(t)
	now := time.Now().UTC()

	// 1) outputsDir：写入 1 条超 7 天过期 + 4 条新鲜记录，测试按 TTL 与数量上限 2 清理。
	_ = store.saveLocalOutput(localOutput{ResultID: "0000000000000001", Filename: "expired.png", CreatedAt: now.Add(-8 * 24 * time.Hour)})
	for i := 1; i <= 4; i++ {
		_ = store.saveLocalOutput(localOutput{
			ResultID:  fmt.Sprintf("000000000000001%d", i),
			Filename:  fmt.Sprintf("f%d.png", i),
			CreatedAt: now.Add(-time.Duration(5-i) * time.Hour),
		})
	}
	removedOutputs := store.cleanupExpiredOutputs(now, 7*24*time.Hour, 2)
	if removedOutputs != 3 {
		t.Fatalf("removedOutputs = %d, want 3 (1 expired + 2 oldest over maxCount)", removedOutputs)
	}
	if _, err := store.loadLocalOutput("0000000000000013"); err != nil {
		t.Fatalf("newest output 3 should be retained: %v", err)
	}
	if _, err := store.loadLocalOutput("0000000000000014"); err != nil {
		t.Fatalf("newest output 4 should be retained: %v", err)
	}

	// 2) outboxDir：正常待投递 outbox 即使超过 7 天也绝不被误删；仅清理 LeaseRejected=true 的超期/超上限记录。
	_ = store.saveOutbox(outboxItem{
		RequestID: "req-normal-old",
		Body:      jsonMap{"leaseToken": "l-ok"},
		CreatedAt: now.Add(-10 * 24 * time.Hour),
	})
	_ = store.saveOutbox(outboxItem{
		RequestID:     "req-rejected-expired",
		Body:          jsonMap{"leaseToken": "l-rej-0"},
		LeaseRejected: true,
		RejectedAt:    now.Add(-8 * 24 * time.Hour),
		CreatedAt:     now.Add(-8 * 24 * time.Hour),
	})
	for i := 1; i <= 3; i++ {
		_ = store.saveOutbox(outboxItem{
			RequestID:     fmt.Sprintf("req-rejected-%d", i),
			Body:          jsonMap{"leaseToken": fmt.Sprintf("l-rej-%d", i)},
			LeaseRejected: true,
			RejectedAt:    now.Add(-time.Duration(4-i) * time.Hour),
			CreatedAt:     now.Add(-time.Duration(4-i) * time.Hour),
		})
	}
	removedRejected := store.cleanupRejectedOutbox(now, 7*24*time.Hour, 2)
	if removedRejected != 2 {
		t.Fatalf("removedRejected = %d, want 2 (1 expired + 1 oldest over maxCount)", removedRejected)
	}
	if !store.hasOutbox("req-normal-old") {
		t.Fatal("normal pending outbox must never be deleted by rejected cleanup")
	}
	if store.hasOutbox("req-rejected-expired") || store.hasOutbox("req-rejected-1") {
		t.Fatal("expired/oldest rejected outbox should be deleted")
	}
	if !store.hasOutbox("req-rejected-2") || !store.hasOutbox("req-rejected-3") {
		t.Fatal("newest rejected outbox items within limit should be retained")
	}
}

func TestBackgroundLoopsRespectContextCancellation(t *testing.T) {
	store := newTestRecoveryStore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
	}))
	defer srv.Close()

	options := bridgeOptions{Server: srv.URL, Token: "token", Comfy: srv.URL}
	ctx, cancel := context.WithCancel(context.Background())

	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); heartbeatLoop(ctx, options) }()
	go func() { defer wg.Done(); inspectLoop(ctx, options) }()
	go func() { defer wg.Done(); outboxLoop(ctx, options, store) }()
	go func() { defer wg.Done(); maintenanceLoop(ctx, store) }()

	time.Sleep(30 * time.Millisecond)
	cancel()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("background goroutines did not exit cleanly after context cancellation")
	}
}
