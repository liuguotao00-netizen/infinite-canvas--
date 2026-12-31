package ipc

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"mfncanvas/bridge/internal/gate"
	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/transport"
)

func TestIPCAuthOriginGuardAndCloudOverviewOmitsDramas(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MFN_BRIDGE_HOME", dir)

	var dramaCalls atomic.Int32
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/v1/whoami":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"userId":   "u_1",
					"username": "designer",
					"wallet":   map[string]any{"balanceCredits": 128.5, "creditsEnabled": true},
				},
			})
		case "/api/bridge/v1/canvases":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"canvases": []map[string]any{{"id": "cv_1", "title": "电商分镜"}},
					"total":    1,
				},
			})
		case "/api/bridge/v1/dramas":
			dramaCalls.Add(1)
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cloudSrv.Close()

	store, err := identity.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_ = store.SaveBinding(&identity.ServerBinding{
		ServerOrigin: cloudSrv.URL,
		DeviceID:     "dev_ipc",
		PublicKey:    base64.RawStdEncoding.EncodeToString(pub),
		PairedAt:     time.Now().UTC(),
	})
	_, _ = store.SaveSecrets(cloudSrv.URL, &identity.SecretBundle{
		PrivateKeyB64: base64.RawStdEncoding.EncodeToString(priv),
		AccessToken:   "tok_ok",
		RefreshToken:  "ref_ok",
	})

	l, err := ledger.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	g := gate.New(dir, l, "b1", "d1", "test", nil)
	tr := transport.NewClient(store, l, g, "b1", "d1")
	srv := NewServer(store, l, g, tr, "secret-123", func(string) (map[string]any, error) {
		return map[string]any{"userCode": "ABCD-EFGH"}, nil
	})
	handler := srv.Routes()

	// 1. 缺失 X-Bridge-IPC-Secret -> 401
	req := httptest.NewRequest(http.MethodGet, "http://localhost/status", nil)
	rw := httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rw.Code)
	}

	// 2. 携带浏览器 Origin 头 -> 即使 Secret 正确也必须返回 403
	req = httptest.NewRequest(http.MethodGet, "http://localhost/status", nil)
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	req.Header.Set("Origin", "https://evil.example")
	rw = httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for browser origin, got %d", rw.Code)
	}

	// 3. 验证已移除 /grant 路由（返回 404）以及 /cloud/overview 正常工作
	req = httptest.NewRequest(http.MethodGet, "http://localhost/grant", nil)
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	rw = httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on removed /grant route, got %d", rw.Code)
	}
	if err := OpenSystemBrowser("file:///etc/passwd"); err == nil {
		t.Fatal("OpenSystemBrowser must reject file:// scheme")
	}
	if err := OpenSystemBrowser("javascript:alert(1)"); err == nil {
		t.Fatal("OpenSystemBrowser must reject javascript: scheme")
	}

	req = httptest.NewRequest(http.MethodGet, "http://localhost/cloud/overview?force=1", nil)
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	rw = httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("expected 200 on /cloud/overview, got %d", rw.Code)
	}
	if dramaCalls.Load() != 0 {
		t.Fatalf("/cloud/overview must NOT request deprecated /dramas endpoint, calls=%d", dramaCalls.Load())
	}
	var overview map[string]any
	if err := json.Unmarshal(rw.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	if overview["connected"] != true || overview["canvasTotal"] != float64(1) {
		t.Fatalf("unexpected overview payload: %#v", overview)
	}
	if _, hasDramas := overview["dramas"]; hasDramas {
		t.Fatalf("deprecated dramas field must not exist in overview: %#v", overview)
	}

	// 4. 验证 /pair/start 正常工作
	req = httptest.NewRequest(http.MethodPost, "http://localhost/pair/start", bytes.NewReader([]byte(`{"serverOrigin":"https://mfn.example.com"}`)))
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	rw = httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("expected 200 on /pair/start, got %d: %s", rw.Code, rw.Body.String())
	}

	// 5. 验证新版 V2 精简 /adapters GET/PUT 结构
	putBody := `{"comfyui":{"endpoint":"http://127.0.0.1:8188","paused":false},"jianying":{"draftsDir":"","paused":true},"rag":{"folders":["/tmp/docs"],"paused":false}}`
	req = httptest.NewRequest(http.MethodPut, "http://localhost/adapters", bytes.NewReader([]byte(putBody)))
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	rw = httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT /adapters, got %d: %s", rw.Code, rw.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "http://localhost/adapters", nil)
	req.Header.Set("X-Bridge-IPC-Secret", "secret-123")
	rw = httptest.NewRecorder()
	handler.ServeHTTP(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /adapters, got %d", rw.Code)
	}
	var adCfg map[string]map[string]any
	if err := json.Unmarshal(rw.Body.Bytes(), &adCfg); err != nil {
		t.Fatal(err)
	}
	if adCfg["comfyui"]["endpoint"] != "http://127.0.0.1:8188" || adCfg["jianying"]["paused"] != true {
		t.Fatalf("unexpected V2 adapter config: %#v", adCfg)
	}
	if _, hasOldEnabled := adCfg["comfyui"]["enabled"]; hasOldEnabled {
		t.Fatalf("legacy enabled field must not exist in V2 adapter config: %#v", adCfg)
	}
}
