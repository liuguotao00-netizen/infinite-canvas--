package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
)

type fakeBridgeHandler struct {
	mu              sync.Mutex
	modelCalls      int
	toolCalls       int
	validationCalls int
	eventCalls      int
	lastModel       agentdto.BridgeModelRequest
	lastFence       agentdto.RunLeaseFence
	staleRuns       map[string]bool
	modelErr        error
}

func (f *fakeBridgeHandler) isStale(fence agentdto.RunLeaseFence) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.staleRuns != nil && f.staleRuns[fence.RunID]
}

func (f *fakeBridgeHandler) HandleModel(_ context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeModelRequest) (agentdto.BridgeModelResponse, error) {
	if f.isStale(fence) {
		return agentdto.BridgeModelResponse{}, application.ErrStaleLease
	}
	f.mu.Lock()
	injectedErr := f.modelErr
	f.mu.Unlock()
	if injectedErr != nil {
		return agentdto.BridgeModelResponse{}, injectedErr
	}
	f.mu.Lock()
	f.modelCalls++
	f.lastModel = req
	f.lastFence = fence
	f.mu.Unlock()
	return agentdto.BridgeModelResponse{Text: "bridge-ok:" + fence.RunID + ":" + fence.LeaseOwner}, nil
}

func (f *fakeBridgeHandler) HandleTool(_ context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeToolRequest) (agentdto.BridgeToolResponse, error) {
	if f.isStale(fence) {
		return agentdto.BridgeToolResponse{}, application.ErrStaleLease
	}
	f.mu.Lock()
	f.toolCalls++
	f.lastFence = fence
	f.mu.Unlock()
	return agentdto.BridgeToolResponse{Content: []agentdto.BridgeContent{{Type: "text", Text: "tool:" + fence.RunID + ":" + req.Name}}}, nil
}

func (f *fakeBridgeHandler) HandleEvent(_ context.Context, fence agentdto.RunLeaseFence, _ agentdto.BridgeEventRequest) error {
	if f.isStale(fence) {
		return application.ErrStaleLease
	}
	f.mu.Lock()
	f.eventCalls++
	f.lastFence = fence
	f.mu.Unlock()
	return nil
}

func (f *fakeBridgeHandler) HandleToolValidation(_ context.Context, fence agentdto.RunLeaseFence, _ agentdto.BridgeToolValidationRequest) (agentdto.BridgeToolResponse, error) {
	if f.isStale(fence) {
		return agentdto.BridgeToolResponse{}, application.ErrStaleLease
	}
	f.mu.Lock()
	f.validationCalls++
	f.lastFence = fence
	f.mu.Unlock()
	return agentdto.BridgeToolResponse{Content: []agentdto.BridgeContent{{Type: "text", Text: "validation-ok:" + fence.RunID}}}, nil
}

var _ application.BridgeHandler = (*fakeBridgeHandler)(nil)

func doBridge(t *testing.T, method, targetURL, token, body string) (*http.Response, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, targetURL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var payload map[string]any
	_ = json.Unmarshal(bytes.TrimSpace(raw), &payload)
	return resp, payload
}

func TestBridgeServerLoopbackBearerAndDTOBoundary(t *testing.T) {
	handler := &fakeBridgeHandler{}
	server, err := New(handler)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Close(ctx)
	})
	fence := agentdto.RunLeaseFence{RunID: "run-bridge", LeaseOwner: "owner-1", LeaseEpoch: 3}
	token, base, err := server.RegisterRun(fence, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) < 32 {
		t.Fatalf("token too short: %d", len(token))
	}
	if !strings.HasPrefix(base, "http://127.0.0.1:") || !strings.HasSuffix(base, "/bridge/runs/run-bridge") {
		t.Fatalf("bridge url format wrong: %s", base)
	}

	modelBody := `{"protocolVersion":1,"runId":"run-bridge","model":{"id":"m1"},"messages":[],"tools":[]}`
	resp, _ := doBridge(t, http.MethodPost, base+"/model", "", modelBody)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing bearer should 401, got %d", resp.StatusCode)
	}
	resp, _ = doBridge(t, http.MethodPost, base+"/model", "wrong", modelBody)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong bearer should 401, got %d", resp.StatusCode)
	}
	resp, _ = doBridge(t, http.MethodGet, base+"/model", token, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET model should 405, got %d", resp.StatusCode)
	}
	resp, payload := doBridge(t, http.MethodPost, base+"/model", token, modelBody)
	if resp.StatusCode != http.StatusOK || payload["text"] != "bridge-ok:run-bridge:owner-1" || handler.modelCalls != 1 {
		t.Fatalf("valid model call failed: status=%d payload=%v calls=%d", resp.StatusCode, payload, handler.modelCalls)
	}
	if handler.lastFence != fence {
		t.Fatalf("handler did not receive bound fence: got %+v want %+v", handler.lastFence, fence)
	}
	// 请求体未知字段必须被严格拒绝。
	resp, _ = doBridge(t, http.MethodPost, base+"/model", token, `{"protocolVersion":1,"runId":"run-bridge","unknown":true}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field should 400, got %d", resp.StatusCode)
	}
	resp, _ = doBridge(t, http.MethodPost, base+"/model", token, `{"protocolVersion":1,"runId":"other-run"}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("mismatched run body should 403, got %d", resp.StatusCode)
	}
	resp, payload = doBridge(t, http.MethodPost, base+"/tool", token, `{"protocolVersion":1,"runId":"run-bridge","callId":"c1","name":"get_canvas_summary","arguments":{}}`)
	if resp.StatusCode != http.StatusOK || handler.toolCalls != 1 || !strings.Contains(payload["content"].([]any)[0].(map[string]any)["text"].(string), "tool:run-bridge:get_canvas_summary") {
		t.Fatalf("tool call failed: status=%d payload=%v calls=%d", resp.StatusCode, payload, handler.toolCalls)
	}
	resp, payload = doBridge(t, http.MethodPost, base+"/tool-validation", token, `{"protocolVersion":1,"runId":"run-bridge","callId":"c2","name":"get_node","arguments":{}}`)
	if resp.StatusCode != http.StatusOK || handler.validationCalls != 1 || !strings.Contains(payload["content"].([]any)[0].(map[string]any)["text"].(string), "validation-ok:run-bridge") {
		t.Fatalf("tool-validation call failed: status=%d payload=%v calls=%d", resp.StatusCode, payload, handler.validationCalls)
	}
	resp, payload = doBridge(t, http.MethodPost, base+"/event", token, `{"protocolVersion":1,"runId":"run-bridge","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusOK || handler.eventCalls != 1 || payload["ok"] != true {
		t.Fatalf("event call failed: status=%d payload=%v calls=%d", resp.StatusCode, payload, handler.eventCalls)
	}
	server.UnregisterRun(token)
	resp, _ = doBridge(t, http.MethodPost, base+"/event", token, `{"protocolVersion":1,"runId":"run-bridge","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unregistered token should 401, got %d", resp.StatusCode)
	}
}

// TestSingleBridgePortMultiplexesConcurrentRuns 验证进程级单一共享端口 Bridge：
//  1. 多个并发 Run 共享同一监听端口与 http.Server，各自持有独立 sessionToken 与不可变 RunLeaseFence；
//  2. 持 Run A 的 Token 访问 Run B 的 URL 必须返回 403 禁止串台；
//  3. Run A 返回 ErrStaleLease 时仅注销 Run A 自身的 Token 并触发 Run A 的 cancel()，
//     严禁关闭共享 HTTP Server，Run B 的全部 4 个端点继续正常服务。
func TestSingleBridgePortMultiplexesConcurrentRuns(t *testing.T) {
	handler := &fakeBridgeHandler{staleRuns: map[string]bool{}}
	server, err := New(handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Close(ctx)
	})

	var cancelACount, cancelBCount atomic.Int32
	fenceA := agentdto.RunLeaseFence{RunID: "run-alpha", LeaseOwner: "inst-a", LeaseEpoch: 1}
	fenceB := agentdto.RunLeaseFence{RunID: "run-beta", LeaseOwner: "inst-b", LeaseEpoch: 2}
	tokenA, urlA, err := server.RegisterRun(fenceA, func() { cancelACount.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	tokenB, urlB, err := server.RegisterRun(fenceB, func() { cancelBCount.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	if tokenA == tokenB {
		t.Fatal("distinct runs must have distinct bearer tokens")
	}
	parsedA, err := url.Parse(urlA)
	if err != nil {
		t.Fatal(err)
	}
	parsedB, err := url.Parse(urlB)
	if err != nil {
		t.Fatal(err)
	}
	if parsedA.Host != parsedB.Host {
		t.Fatalf("concurrent runs must share single port: %s vs %s", parsedA.Host, parsedB.Host)
	}
	if server.ActiveSessionCount() != 2 {
		t.Fatalf("expected 2 active sessions, got %d", server.ActiveSessionCount())
	}

	// 跨 Run 串台隔离：持 tokenA 访问 run-beta 必须 403。
	resp, payload := doBridge(t, http.MethodPost, urlB+"/model", tokenA, `{"protocolVersion":1,"runId":"run-beta","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusForbidden || payload["code"] != "run_mismatch" {
		t.Fatalf("cross-run token must be rejected with 403, got %d payload=%v", resp.StatusCode, payload)
	}

	// 并发调用两路 Run，互不干扰。
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			r, p := doBridge(t, http.MethodPost, urlA+"/model", tokenA, `{"protocolVersion":1,"runId":"run-alpha","model":{"id":"m1"},"messages":[]}`)
			if r.StatusCode != http.StatusOK || p["text"] != "bridge-ok:run-alpha:inst-a" {
				errs <- context.DeadlineExceeded
			}
		}()
		go func() {
			defer wg.Done()
			r, p := doBridge(t, http.MethodPost, urlB+"/model", tokenB, `{"protocolVersion":1,"runId":"run-beta","model":{"id":"m1"},"messages":[]}`)
			if r.StatusCode != http.StatusOK || p["text"] != "bridge-ok:run-beta:inst-b" {
				errs <- context.DeadlineExceeded
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent bridge request failed: %v", err)
	}

	// 模拟 Run A 失租：仅注销 tokenA 并调用 cancelA，绝不能关闭共享 HTTP Server 或影响 Run B。
	handler.mu.Lock()
	handler.staleRuns["run-alpha"] = true
	handler.mu.Unlock()

	resp, payload = doBridge(t, http.MethodPost, urlA+"/event", tokenA, `{"protocolVersion":1,"runId":"run-alpha","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusConflict || payload["code"] != "stale_lease" {
		t.Fatalf("stale lease should return 409 stale_lease, got %d payload=%v", resp.StatusCode, payload)
	}
	if cancelACount.Load() != 1 {
		t.Fatalf("stale run A cancel must be called once, got %d", cancelACount.Load())
	}
	if cancelBCount.Load() != 0 {
		t.Fatalf("unrelated run B cancel must not be called, got %d", cancelBCount.Load())
	}
	if server.ActiveSessionCount() != 1 {
		t.Fatalf("only stale session A should be unregistered, remaining=%d", server.ActiveSessionCount())
	}
	// tokenA 已被注销，再次请求直接 401。
	resp, _ = doBridge(t, http.MethodPost, urlA+"/model", tokenA, `{"protocolVersion":1,"runId":"run-alpha","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked stale tokenA should 401, got %d", resp.StatusCode)
	}
	// Run B 在共享端口上全部 4 端点持续正常服务！
	resp, payload = doBridge(t, http.MethodPost, urlB+"/model", tokenB, `{"protocolVersion":1,"runId":"run-beta","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusOK || payload["text"] != "bridge-ok:run-beta:inst-b" {
		t.Fatalf("run B /model must survive run A stale lease: status=%d payload=%v", resp.StatusCode, payload)
	}
	resp, _ = doBridge(t, http.MethodPost, urlB+"/tool", tokenB, `{"protocolVersion":1,"runId":"run-beta","callId":"c-b","name":"get_canvas_summary","arguments":{}}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("run B /tool failed: status=%d", resp.StatusCode)
	}
	resp, _ = doBridge(t, http.MethodPost, urlB+"/tool-validation", tokenB, `{"protocolVersion":1,"runId":"run-beta","callId":"c-bv","name":"get_node","arguments":{}}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("run B /tool-validation failed: status=%d", resp.StatusCode)
	}
	resp, payload = doBridge(t, http.MethodPost, urlB+"/event", tokenB, `{"protocolVersion":1,"runId":"run-beta","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusOK || payload["ok"] != true {
		t.Fatalf("run B /event failed: status=%d payload=%v", resp.StatusCode, payload)
	}
}

// TestBridgeDecodeErrorSanitizedCallbackErrorAndStartCloseLifecycle 验证：
//  1. DecodeJSONWithLimit 失败统一返回 BridgeErrorResponse{code, message}；
//  2. 内部回调报错脱敏，绝不向外暴露 err.Error() 细节；
//  3. Start() 遇端口冲突立即失败，Close 等待 serveDone 退出且重复调用幂等。
func TestBridgeDecodeErrorSanitizedCallbackErrorAndStartCloseLifecycle(t *testing.T) {
	handler := &fakeBridgeHandler{}
	server, err := New(handler)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	fence := agentdto.RunLeaseFence{RunID: "run-err-check", LeaseOwner: "owner-1", LeaseEpoch: 1}
	token, base, err := server.RegisterRun(fence, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 未知字段必须返回 Bridge 协议错误形状 {code: "invalid_request", message: "..."}，而非平台信封。
	resp, payload := doBridge(t, http.MethodPost, base+"/model", token, `{"protocolVersion":1,"runId":"run-err-check","unknownField":123}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", resp.StatusCode)
	}
	if payload["code"] != "invalid_request" || strings.TrimSpace(payload["message"].(string)) == "" {
		t.Fatalf("decode error must use BridgeErrorResponse{code, message}, got %+v", payload)
	}
	if _, hasPlatformMsg := payload["msg"]; hasPlatformMsg {
		t.Fatalf("bridge error must not leak platform envelope field msg: %+v", payload)
	}

	// 内部错误细节（如 DSN/密钥）不得裸出至响应体。
	handler.mu.Lock()
	handler.modelErr = errors.New("dial postgres://admin:supersecret@10.0.0.1:5432/prod failed")
	handler.mu.Unlock()
	resp, payload = doBridge(t, http.MethodPost, base+"/model", token, `{"protocolVersion":1,"runId":"run-err-check","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("internal callback error status = %d, want 500", resp.StatusCode)
	}
	msg, _ := payload["message"].(string)
	if payload["code"] != "bridge_error" || msg != "Bridge 内部处理失败" || strings.Contains(msg, "supersecret") || strings.Contains(msg, "postgres://") {
		t.Fatalf("internal error must be sanitized: %+v", payload)
	}

	// 端口冲突在 Start() 即失败。
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	conflictServer, err := NewWithAddr(handler, occupied.Addr().String(), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := conflictServer.Start(); err == nil {
		t.Fatal("Start() on occupied address must fail immediately")
	}

	// Close 必须等待 serveDone 退出且重复调用幂等。
	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Close(closeCtx); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	select {
	case <-server.serveDone:
	default:
		t.Fatal("Close returned before http.Server Serve goroutine exited")
	}
	if err := server.Close(closeCtx); err != nil {
		t.Fatalf("second Close must be idempotent, got %v", err)
	}
}

// TestBridgeServerStatelessMultiInstanceRedisAuthAndRevocation 验证 BLK-25 多实例无状态 Bridge 鉴权闭环：
//  1. 实例 A 注册会话后写入 Redis (mfncanvas:agent:bridge:session:<runID>)，仅存 SHA-256 哈希与 fence，不存明文 token；
//  2. 实例 B（空内存、共享同一 miniredis、配置无状态默认 handler）收到实例 A 签发的合法 Bearer 请求时正常放行并还原完整 fence；
//  3. 非法 token 或错误 runID 仍严格返回 401；
//  4. 每次桥接回调自动刷新 10 分钟 TTL；旧代次注销绝不误删新代次 Redis 会话；注销或失租后立刻 401。
func TestBridgeServerStatelessMultiInstanceRedisAuthAndRevocation(t *testing.T) {
	mr := miniredis.RunT(t)
	redisA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	redisB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = redisA.Close()
		_ = redisB.Close()
	})

	handlerA := &fakeBridgeHandler{staleRuns: map[string]bool{}}
	handlerB := &fakeBridgeHandler{staleRuns: map[string]bool{}}

	serverA, err := New(handlerA)
	if err != nil {
		t.Fatal(err)
	}
	serverA.WithRedis(redisA)
	serverB, err := NewWithAddr(nil, "127.0.0.1:0", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	serverB.SetRedisClient(redisB).SetHandler(handlerB)
	if err := serverB.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = serverA.Close(ctx)
		_ = serverB.Close(ctx)
	})

	fence := agentdto.RunLeaseFence{RunID: "run-multi-1", LeaseOwner: "inst-a", LeaseEpoch: 7}
	token, _, err := serverA.RegisterRun(fence, nil)
	if err != nil {
		t.Fatalf("serverA.RegisterRun failed: %v", err)
	}
	if serverB.ActiveSessionCount() != 0 {
		t.Fatalf("serverB memory sessions = %d, want 0", serverB.ActiveSessionCount())
	}

	// 验证 Redis 中仅保存 tokenSha256 + fence + ownerInstanceId，不含明文 token，且 TTL 约为 10 分钟。
	redisKey := bridgeSessionRedisKey("run-multi-1")
	storedRaw, err := mr.Get(redisKey)
	if err != nil {
		t.Fatalf("expected redis session key %s: %v", redisKey, err)
	}
	if strings.Contains(storedRaw, token) {
		t.Fatal("redis bridge session must never store plaintext bearer token")
	}
	if ttl := mr.TTL(redisKey); ttl <= 9*time.Minute || ttl > 10*time.Minute {
		t.Fatalf("initial redis session TTL = %v, want ~10m", ttl)
	}

	// 推进时钟 5 分钟，随后将合法请求路由到空内存的实例 B，验证全部 4 个端点放行、fence 完整还原且 TTL 被续期。
	mr.FastForward(5 * time.Minute)
	if ttl := mr.TTL(redisKey); ttl > 6*time.Minute {
		t.Fatalf("expected TTL reduced after fast-forward, got %v", ttl)
	}

	baseB := serverB.URL() + bridgeRunsPrefix + "run-multi-1"
	resp, payload := doBridge(t, http.MethodPost, baseB+"/model", token, `{"protocolVersion":1,"runId":"run-multi-1","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusOK || payload["text"] != "bridge-ok:run-multi-1:inst-a" {
		t.Fatalf("stateless model call on instance B failed: status=%d payload=%v", resp.StatusCode, payload)
	}
	if handlerB.lastFence != fence {
		t.Fatalf("instance B handler fence = %+v, want %+v", handlerB.lastFence, fence)
	}
	if ttl := mr.TTL(redisKey); ttl <= 9*time.Minute {
		t.Fatalf("bridge callback must renew redis TTL back to 10m, got %v", ttl)
	}

	resp, _ = doBridge(t, http.MethodPost, baseB+"/tool", token, `{"protocolVersion":1,"runId":"run-multi-1","callId":"c1","name":"get_canvas_summary","arguments":{}}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stateless tool call on instance B failed: status=%d", resp.StatusCode)
	}
	resp, _ = doBridge(t, http.MethodPost, baseB+"/tool-validation", token, `{"protocolVersion":1,"runId":"run-multi-1","callId":"c2","name":"get_node","arguments":{}}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stateless tool-validation call on instance B failed: status=%d", resp.StatusCode)
	}
	resp, payload = doBridge(t, http.MethodPost, baseB+"/event", token, `{"protocolVersion":1,"runId":"run-multi-1","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusOK || payload["ok"] != true {
		t.Fatalf("stateless event call on instance B failed: status=%d payload=%v", resp.StatusCode, payload)
	}

	// 非法 token 与未知 runID 在实例 B 仍必须 401。
	resp, _ = doBridge(t, http.MethodPost, baseB+"/model", "invalid-token-xyz", `{"protocolVersion":1,"runId":"run-multi-1","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token on instance B should 401, got %d", resp.StatusCode)
	}
	resp, _ = doBridge(t, http.MethodPost, serverB.URL()+bridgeRunsPrefix+"run-unknown/model", token, `{"protocolVersion":1,"runId":"run-unknown","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token against unknown run on instance B should 401, got %d", resp.StatusCode)
	}

	// 模拟租约切换：实例 A/新代次覆盖注册同一 runID，旧代次延迟 UnregisterRun 不得误删新代次会话。
	fenceEpoch8 := agentdto.RunLeaseFence{RunID: "run-multi-1", LeaseOwner: "inst-a-new", LeaseEpoch: 8}
	token2, _, err := serverA.RegisterRun(fenceEpoch8, nil)
	if err != nil {
		t.Fatalf("re-register run-multi-1 failed: %v", err)
	}
	serverA.UnregisterRun(token)
	resp, payload = doBridge(t, http.MethodPost, baseB+"/model", token2, `{"protocolVersion":1,"runId":"run-multi-1","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusOK || payload["text"] != "bridge-ok:run-multi-1:inst-a-new" {
		t.Fatalf("old epoch unregister must not evict new epoch redis session: status=%d payload=%v", resp.StatusCode, payload)
	}

	// 正常注销当前代次后，Redis key 立即被 DEL，实例 B 立刻 401。
	serverA.UnregisterRun(token2)
	if mr.Exists(redisKey) {
		t.Fatalf("expected redis session key %s deleted after UnregisterRun", redisKey)
	}
	resp, _ = doBridge(t, http.MethodPost, baseB+"/model", token2, `{"protocolVersion":1,"runId":"run-multi-1","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token on instance B should 401, got %d", resp.StatusCode)
	}

	// 跨实例回调命中 ErrStaleLease 时，实例 B 同步清理 Redis 会话并返回 409，随后再次请求 401。
	token3, _, err := serverA.RegisterRun(agentdto.RunLeaseFence{RunID: "run-stale-xinst", LeaseOwner: "inst-a", LeaseEpoch: 9}, nil)
	if err != nil {
		t.Fatal(err)
	}
	handlerB.mu.Lock()
	handlerB.staleRuns["run-stale-xinst"] = true
	handlerB.mu.Unlock()
	staleBaseB := serverB.URL() + bridgeRunsPrefix + "run-stale-xinst"
	resp, payload = doBridge(t, http.MethodPost, staleBaseB+"/event", token3, `{"protocolVersion":1,"runId":"run-stale-xinst","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusConflict || payload["code"] != "stale_lease" {
		t.Fatalf("expected 409 stale_lease on instance B, got status=%d payload=%v", resp.StatusCode, payload)
	}
	if mr.Exists(bridgeSessionRedisKey("run-stale-xinst")) {
		t.Fatal("stale lease on stateless instance B must revoke redis session")
	}
	resp, _ = doBridge(t, http.MethodPost, staleBaseB+"/event", token3, `{"protocolVersion":1,"runId":"run-stale-xinst","event":{"type":"message_start"}}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("subsequent call after stale lease revocation should 401, got %d", resp.StatusCode)
	}
}

// TestBridgeRenewRunSessionRebuildsDeletedRedisKeyForCrossInstanceCallback 对抗测试：
// 模拟 Redis 重启丢 key（mr.Del）后，发起实例 A 调用心跳续期 RenewRunSession 自动重建 Redis key，
// 空内存实例 B 收到跨实例回调立即返回 200 且完整还原 RunLeaseFence。
func TestBridgeRenewRunSessionRebuildsDeletedRedisKeyForCrossInstanceCallback(t *testing.T) {
	mr := miniredis.RunT(t)
	redisA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	redisB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = redisA.Close()
		_ = redisB.Close()
	})

	handlerA := &fakeBridgeHandler{}
	handlerB := &fakeBridgeHandler{}
	serverA, err := New(handlerA)
	if err != nil {
		t.Fatal(err)
	}
	serverA.SetRedisClient(redisA)
	serverB, err := New(handlerB)
	if err != nil {
		t.Fatal(err)
	}
	serverB.SetRedisClient(redisB)
	if err := serverB.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = serverA.Close(ctx)
		_ = serverB.Close(ctx)
	})

	fence := agentdto.RunLeaseFence{RunID: "run-rebuild-1", LeaseOwner: "inst-a", LeaseEpoch: 11}
	token, _, err := serverA.RegisterRun(fence, nil)
	if err != nil {
		t.Fatalf("RegisterRun: %v", err)
	}
	redisKey := bridgeSessionRedisKey("run-rebuild-1")
	if !mr.Exists(redisKey) {
		t.Fatalf("expected redis key %s after RegisterRun", redisKey)
	}

	// 模拟 Redis 重启丢失所有 key：此时空内存实例 B 回调应 401。
	mr.Del(redisKey)
	if mr.Exists(redisKey) {
		t.Fatalf("expected redis key %s deleted", redisKey)
	}
	baseB := serverB.URL() + bridgeRunsPrefix + "run-rebuild-1"
	resp, _ := doBridge(t, http.MethodPost, baseB+"/model", token, `{"protocolVersion":1,"runId":"run-rebuild-1","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 while redis key missing, got %d", resp.StatusCode)
	}

	// 发起实例 A 心跳续期：Expire 返回 false 且本机 sessions 仍活跃 -> 自动 Set 重建 Redis key。
	if err := serverA.RenewRunSession(context.Background(), "run-rebuild-1"); err != nil {
		t.Fatalf("RenewRunSession failed: %v", err)
	}
	if !mr.Exists(redisKey) {
		t.Fatalf("expected redis key %s rebuilt by RenewRunSession", redisKey)
	}
	if ttl := mr.TTL(redisKey); ttl <= 9*time.Minute || ttl > 10*time.Minute {
		t.Fatalf("rebuilt redis session TTL = %v, want ~10m", ttl)
	}

	// 跨实例 B 回调立即恢复 200 且还原完整 fence。
	resp, payload := doBridge(t, http.MethodPost, baseB+"/model", token, `{"protocolVersion":1,"runId":"run-rebuild-1","model":{"id":"m1"},"messages":[]}`)
	if resp.StatusCode != http.StatusOK || payload["text"] != "bridge-ok:run-rebuild-1:inst-a" {
		t.Fatalf("cross-instance callback after rebuild failed: status=%d payload=%v", resp.StatusCode, payload)
	}
	if handlerB.lastFence != fence {
		t.Fatalf("instance B handler fence = %+v, want %+v", handlerB.lastFence, fence)
	}
}
