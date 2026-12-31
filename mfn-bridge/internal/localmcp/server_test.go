package localmcp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/identity"
)

func setupTestLocalMCPStore(t *testing.T, cloudURL string) *identity.Store {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("MFN_BRIDGE_HOME", dir)

	store, err := identity.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_ = store.SaveBinding(&identity.ServerBinding{
		ServerOrigin: cloudURL,
		DeviceID:     "dev_mcp",
		PublicKey:    base64.RawStdEncoding.EncodeToString(pub),
		PairedAt:     time.Now().UTC(),
	})
	_, _ = store.SaveSecrets(cloudURL, &identity.SecretBundle{
		PrivateKeyB64: base64.RawStdEncoding.EncodeToString(priv),
		AccessToken:   "tok_mcp",
		RefreshToken:  "ref_mcp",
	})
	_ = cloudapi.SaveContext(dir, cloudapi.WorkingContext{DefaultCanvasID: "canvas_default_1"})
	return store
}

func TestLocalMCPFixedUnifiedToolSurface(t *testing.T) {
	var toolsListCalls atomic.Int32
	var lastQueryBody, lastProposeBody map[string]any
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/v1/tools":
			toolsListCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"tools": []map[string]any{
						{"name": "knowledge_search", "domain": "read"},
						{"name": "generate_image", "domain": "media"},
					},
				},
			})
		case "/api/bridge/v1/whoami":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"userId": "u_mcp"}})
		case "/api/bridge/v1/tools/query":
			_ = json.NewDecoder(r.Body).Decode(&lastQueryBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"total": 1}})
		case "/api/bridge/v1/tools/propose":
			_ = json.NewDecoder(r.Body).Decode(&lastProposeBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"approval": map[string]any{"state": "pending"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cloudSrv.Close()

	store := setupTestLocalMCPStore(t, cloudSrv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := BuildServer(ctx, store)
	if err != nil {
		t.Fatalf("BuildServer failed: %v", err)
	}
	// 硬切验证：启动 BuildServer 绝不再访问 /api/bridge/v1/tools 动态平铺注册。
	if toolsListCalls.Load() != 0 {
		t.Fatalf("BuildServer must not call /tools on startup, got %d calls", toolsListCalls.Load())
	}

	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, t1, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	listed, err := sess.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"mfn_whoami",
		"mfn_wallet_balance",
		"mfn_list_canvases",
		"mfn_create_canvas",
		"mfn_get_canvas",
		"mfn_apply_canvas_ops",
		"mfn_list_assets",
		"mfn_list_resources",
		"mfn_get_resource",
		"mfn_list_models",
		"mfn_get_model_schema",
		"mfn_get_task",
		"mfn_list_platform_tools",
		"mfn_query_platform_tool",
		"mfn_propose_platform_action",
		"mfn_platform_work",
	}
	if len(listed.Tools) != len(expected) {
		t.Fatalf("expected exactly %d tools, got %d", len(expected), len(listed.Tools))
	}
	names := map[string]bool{}
	for _, tool := range listed.Tools {
		names[tool.Name] = true
	}
	for _, must := range expected {
		if !names[must] {
			t.Fatalf("expected MCP tool %q to be registered, got %v", must, names)
		}
	}
	if names["knowledge_search"] || names["generate_image"] {
		t.Fatalf("dynamic platform tools must not be flattened into top-level tools/list: %v", names)
	}

	// 通过单源只读网关调用 knowledge_search
	if _, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "mfn_query_platform_tool",
		Arguments: map[string]any{"name": "knowledge_search", "args": map[string]any{"query": "主图构图"}},
	}); err != nil {
		t.Fatalf("CallTool mfn_query_platform_tool failed: %v", err)
	}
	if lastQueryBody["name"] != "knowledge_search" || lastQueryBody["projectId"] != "canvas_default_1" {
		t.Fatalf("unexpected /tools/query payload: %#v", lastQueryBody)
	}

	// 通过单源提案网关调用 generate_image
	if _, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "mfn_propose_platform_action",
		Arguments: map[string]any{"name": "generate_image", "args": map[string]any{"nodeId": "n_1", "prompt": "阳光下的玻璃杯"}},
	}); err != nil {
		t.Fatalf("CallTool mfn_propose_platform_action failed: %v", err)
	}
	if lastProposeBody["name"] != "generate_image" || lastProposeBody["projectId"] != "canvas_default_1" {
		t.Fatalf("unexpected /tools/propose payload: %#v", lastProposeBody)
	}
}

func TestValidateLoopbackAddr(t *testing.T) {
	valid := []string{
		"",
		"127.0.0.1:8765",
		"[::1]:8765",
	}
	for _, addr := range valid {
		if _, err := ValidateLoopbackAddr(addr); err != nil {
			t.Fatalf("expected strict loopback IP addr %q to be accepted, got error: %v", addr, err)
		}
	}

	invalid := []string{
		"localhost:8765",
		"127.0.0.2:9000",
		"0.0.0.0:8765",
		"[::]:8765",
		":8765",
		"192.168.1.10:8765",
		"10.0.0.1:8765",
		"example.com:8765",
		"127.0.0.1",
	}
	for _, addr := range invalid {
		if got, err := ValidateLoopbackAddr(addr); err == nil {
			t.Fatalf("expected non-strict-loopback/invalid addr %q to be rejected, got %q", addr, got)
		}
	}
}

func TestStreamableHTTPHandlerFiveLayerZeroTrustAndSpecCompliance(t *testing.T) {
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/v1/whoami":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"userId": "u_http"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cloudSrv.Close()

	store := setupTestLocalMCPStore(t, cloudSrv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := BuildServer(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	const testToken = "mfnmcp_test_token_0123456789abcdef"
	handler := NewStreamableHTTPHandler(ctx, srv, testToken)
	defer handler.Close()

	newAuthedReq := func(method string, body string) *http.Request {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, "http://127.0.0.1:8765/mcp", bytes.NewBufferString(body))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, "http://127.0.0.1:8765/mcp", nil)
		}
		r.Host = "127.0.0.1:8765"
		r.Header.Set("Authorization", "Bearer "+testToken)
		return r
	}

	// 五层零信任防线校验：
	// 防线 1: localhost Host 必须被 403 拒绝（DNS Rebinding 防护）
	badHostReq := newAuthedReq(http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	badHostReq.Host = "localhost:8765"
	badHostRec := httptest.NewRecorder()
	handler.ServeHTTP(badHostRec, badHostReq)
	if badHostRec.Code != http.StatusForbidden {
		t.Fatalf("localhost Host status = %d, want 403", badHostRec.Code)
	}

	// 防线 2: 携带任意 Origin 或 cross-site Sec-Fetch-Site 必须被 403 拒绝
	originReq := newAuthedReq(http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	originReq.Header.Set("Origin", "https://evil.example")
	originRec := httptest.NewRecorder()
	handler.ServeHTTP(originRec, originReq)
	if originRec.Code != http.StatusForbidden {
		t.Fatalf("Origin status = %d, want 403", originRec.Code)
	}
	sfsReq := newAuthedReq(http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	sfsReq.Header.Set("Sec-Fetch-Site", "cross-site")
	sfsRec := httptest.NewRecorder()
	handler.ServeHTTP(sfsRec, sfsReq)
	if sfsRec.Code != http.StatusForbidden {
		t.Fatalf("Sec-Fetch-Site cross-site status = %d, want 403", sfsRec.Code)
	}

	// 防线 3: 缺失或错误 Bearer Token 必须被 401 拒绝
	noAuthReq := newAuthedReq(http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	noAuthReq.Header.Del("Authorization")
	noAuthRec := httptest.NewRecorder()
	handler.ServeHTTP(noAuthRec, noAuthReq)
	if noAuthRec.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d, want 401", noAuthRec.Code)
	}

	// 防线 4: POST 非 application/json 必须返回 415
	ctReq := newAuthedReq(http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	ctReq.Header.Set("Content-Type", "text/plain")
	ctRec := httptest.NewRecorder()
	handler.ServeHTTP(ctRec, ctReq)
	if ctRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain Content-Type status = %d, want 415", ctRec.Code)
	}

	// 防线 5: Batch 超过 20 条必须返回 400
	overBatch := make([]map[string]any, 21)
	for i := range overBatch {
		overBatch[i] = map[string]any{"jsonrpc": "2.0", "id": i + 1, "method": "ping"}
	}
	overBytes, _ := json.Marshal(overBatch)
	overReq := newAuthedReq(http.MethodPost, string(overBytes))
	overRec := httptest.NewRecorder()
	handler.ServeHTTP(overRec, overReq)
	if overRec.Code != http.StatusBadRequest {
		t.Fatalf("batch > 20 status = %d, want 400", overRec.Code)
	}

	// 1) GET 必须返回 405 且包含 Allow: POST, DELETE
	getReq := newAuthedReq(http.MethodGet, "")
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", getRec.Code)
	}
	if allow := getRec.Header().Get("Allow"); allow != "POST, DELETE" {
		t.Fatalf("GET Allow = %q, want %q", allow, "POST, DELETE")
	}

	// 2) POST initialize -> 200 并签发 Mcp-Session-Id
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"http-test","version":"1.0.0"}}}`
	initReq := newAuthedReq(http.MethodPost, initBody)
	initRec := httptest.NewRecorder()
	handler.ServeHTTP(initRec, initReq)
	if initRec.Code != http.StatusOK {
		t.Fatalf("initialize status = %d body=%s, want 200", initRec.Code, initRec.Body.String())
	}
	sessionID := initRec.Header().Get(headerSessionID)
	if sessionID == "" {
		t.Fatalf("expected non-empty %s header", headerSessionID)
	}

	// 3) POST 纯通知 notifications/initialized -> 202 Accepted
	notifBody := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	notifReq := newAuthedReq(http.MethodPost, notifBody)
	notifReq.Header.Set(headerSessionID, sessionID)
	notifRec := httptest.NewRecorder()
	handler.ServeHTTP(notifRec, notifReq)
	if notifRec.Code != http.StatusAccepted {
		t.Fatalf("notification status = %d, want 202", notifRec.Code)
	}

	// 4) POST 批量 JSON-RPC（tools/list + tools/call mfn_whoami）-> 200 数组响应
	batchBody := `[
		{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}},
		{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mfn_whoami","arguments":{}}}
	]`
	batchReq := newAuthedReq(http.MethodPost, batchBody)
	batchReq.Header.Set(headerSessionID, sessionID)
	batchRec := httptest.NewRecorder()
	handler.ServeHTTP(batchRec, batchReq)
	if batchRec.Code != http.StatusOK {
		t.Fatalf("batch status = %d body=%s, want 200", batchRec.Code, batchRec.Body.String())
	}
	var batchResp []map[string]any
	if err := json.Unmarshal(batchRec.Body.Bytes(), &batchResp); err != nil {
		t.Fatalf("batch response must be JSON array: %v body=%s", err, batchRec.Body.String())
	}
	if len(batchResp) != 2 {
		t.Fatalf("batch response len = %d, want 2", len(batchResp))
	}

	// 5) DELETE -> 204 No Content
	delReq := newAuthedReq(http.MethodDelete, "")
	delReq.Header.Set(headerSessionID, sessionID)
	delRec := httptest.NewRecorder()
	handler.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204", delRec.Code)
	}
}
