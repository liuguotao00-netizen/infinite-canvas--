package cloudapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/protocol"
)

func TestClientConcurrentSingleFlightAutoRefreshOn401(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MFN_BRIDGE_HOME", home)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	privB64 := base64.RawStdEncoding.EncodeToString(priv)

	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/v1/whoami":
			auth := r.Header.Get("Authorization")
			if auth == "Bearer expired-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "reason": "unauthorized", "msg": "token expired"})
				return
			}
			if auth != "Bearer fresh-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "reason": "unauthorized", "msg": "unexpected token"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"userId": "u_1", "username": "alice"},
			})
		case "/api/bridge/device-tokens/refresh":
			count := refreshCalls.Add(1)
			if count > 1 {
				// 模拟单次消费 RefreshToken：若并发双花直接返回 401
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "reason": "token_reuse", "msg": "refresh token reused"})
				return
			}
			time.Sleep(30 * time.Millisecond)
			var req struct {
				DeviceID     string `json:"deviceId"`
				RefreshToken string `json:"refreshToken"`
				Timestamp    int64  `json:"timestamp"`
				Signature    string `json:"signature"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			msg := protocol.TokenRefreshMessage(req.DeviceID, protocol.HashToken(req.RefreshToken), req.Timestamp)
			if err := protocol.VerifySignature(pubB64, msg, req.Signature); err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "msg": "bad sig"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"accessToken":  "fresh-token",
					"refreshToken": "rotated-refresh-token",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store, err := identity.NewStore(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBinding(&identity.ServerBinding{
		ServerOrigin: srv.URL,
		DeviceID:     "dev_1",
		PublicKey:    pubB64,
		PairedAt:     time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveSecrets(srv.URL, &identity.SecretBundle{
		PrivateKeyB64: privB64,
		AccessToken:   "expired-token",
		RefreshToken:  "initial-refresh-token",
	}); err != nil {
		t.Fatal(err)
	}

	c := New(store)
	const workers = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out struct {
				UserID   string `json:"userId"`
				Username string `json:"username"`
			}
			if err := c.DoJSON(context.Background(), http.MethodGet, "/whoami", nil, &out); err != nil {
				errCh <- err
				return
			}
			if out.Username != "alice" {
				errCh <- &APIError{Message: "unexpected username: " + out.Username}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent DoJSON failed: %v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected single-flight refresh count = 1, got %d", refreshCalls.Load())
	}
	sec, _, err := store.LoadSecrets(srv.URL)
	if err != nil || sec.AccessToken != "fresh-token" || sec.RefreshToken != "rotated-refresh-token" {
		t.Fatalf("expected rotated secrets persisted, got %#v %v", sec, err)
	}
}

func TestWorkingContextAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	if err := SaveContext(dir, WorkingContext{DefaultCanvasID: "c_stored"}); err != nil {
		t.Fatal(err)
	}
	if got := ResolveCanvasID(dir, ""); got != "c_stored" {
		t.Fatalf("got %q, want c_stored", got)
	}
	t.Setenv("MFN_CANVAS_ID", "c_env")
	if got := ResolveCanvasID(dir, ""); got != "c_env" {
		t.Fatalf("got %q, want c_env", got)
	}
	if got := ResolveCanvasID(dir, "c_explicit"); got != "c_explicit" {
		t.Fatalf("got %q, want c_explicit", got)
	}
	t.Setenv("MFN_SERVER", "https://mfn.example.com/")
	if got := ResolveServerOrigin(""); got != "https://mfn.example.com" {
		t.Fatalf("got %q, want https://mfn.example.com", got)
	}
	conv := EnsureConversationID(dir, "")
	if conv == "" || EnsureConversationID(dir, "") != conv {
		t.Fatalf("expected stable persisted conversation id, got %q", conv)
	}
}

func TestPairingSameOriginVerificationURIAndStreamingUpload(t *testing.T) {
	if _, err := validateSameOriginVerificationURI("https://studio.example.com", "https://evil.example.com/bridge/pair"); err == nil {
		t.Fatal("cross-origin verificationUri must be rejected")
	}
	if _, err := validateSameOriginVerificationURI("https://studio.example.com", "file:///etc/passwd"); err == nil {
		t.Fatal("file:// verificationUri must be rejected")
	}
	got, err := validateSameOriginVerificationURI("https://studio.example.com", "/bridge/pair?code=ABCD-EFGH")
	if err != nil || got != "https://studio.example.com/bridge/pair?code=ABCD-EFGH" {
		t.Fatalf("relative verificationUri resolution failed: got=%q err=%v", got, err)
	}

	// 验证 io.Pipe 流式 multipart 上传
	home := t.TempDir()
	t.Setenv("MFN_BRIDGE_HOME", home)
	var uploadedContent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/bridge/v1/resources/upload" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		buf := make([]byte, 64)
		n, _ := f.Read(buf)
		uploadedContent = string(buf[:n])
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"id": "res_stream_1"}})
	}))
	defer srv.Close()

	store, err := identity.NewStore(home)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.SaveBinding(&identity.ServerBinding{ServerOrigin: srv.URL, DeviceID: "dev_up", PairedAt: time.Now().UTC()})
	_, _ = store.SaveSecrets(srv.URL, &identity.SecretBundle{AccessToken: "tok_up"})

	sampleFile := filepath.Join(home, "sample.txt")
	if err := os.WriteFile(sampleFile, []byte("streaming-pipe-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	var res map[string]any
	if err := New(store).UploadMultipart(context.Background(), "/resources/upload", "file", sampleFile, map[string]string{"kind": "file"}, &res); err != nil {
		t.Fatalf("UploadMultipart failed: %v", err)
	}
	if !strings.Contains(uploadedContent, "streaming-pipe-payload") || res["id"] != "res_stream_1" {
		t.Fatalf("unexpected streaming upload result: content=%q res=%#v", uploadedContent, res)
	}
}
