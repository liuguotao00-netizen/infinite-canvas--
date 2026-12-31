package cloudapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"mfncanvas/bridge/internal/identity"
)

func TestLoopbackCallbackInstantExchangeAndStateGuard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var gotAuthCode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/device-authorizations":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if !strings.HasPrefix(req["callbackUrl"].(string), "http://127.0.0.1:") {
				t.Errorf("expected loopback callbackUrl, got %v", req["callbackUrl"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"deviceCode":    "mfdc_test_01",
					"authorizeUrl":  "/bridge/authorize?token=mfaz_test_token_0123456789abcdef",
					"interval":      30,
					"keyThumbprint": "sha256:testfp",
				},
			})
		case "/api/bridge/device-authorizations/token":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotAuthCode, _ = req["authCode"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"status":       "approved",
					"deviceId":     "brd_loopback_1",
					"deviceName":   "Test Mac",
					"accessToken":  "mfba_tok_1",
					"refreshToken": "mfbr_tok_1",
					"userId":       "u_1",
					"username":     "creator",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	store, err := identity.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	cb, err := StartLoopbackCallback(ctx)
	if err != nil {
		t.Fatalf("StartLoopbackCallback failed: %v", err)
	}
	defer cb.Close()

	sess, err := InitiatePairing(ctx, store, srv.URL, "Test Mac", "2.1.0", cb.CallbackURL(), cb.State())
	if err != nil {
		t.Fatalf("InitiatePairing failed: %v", err)
	}
	if !strings.Contains(sess.AuthorizeURL, "/bridge/authorize?token=mfaz_") {
		t.Fatalf("unexpected AuthorizeURL: %q", sess.AuthorizeURL)
	}

	// 1. 非法 state 必须返回 400 且不唤醒完成通道
	badResp, err := http.Get(cb.CallbackURL() + "?code=mfac_bad&state=wrong_state")
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid state, got %d", badResp.StatusCode)
	}

	// 2. 合法 state + code 触发毫秒级换票（无需等待 30s 轮询间隔）
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- CompletePairing(ctx, store, sess, cb)
	}()

	q := url.Values{}
	q.Set("code", "mfac_instant_code_123")
	q.Set("state", cb.State())
	okResp, err := http.Get(cb.CallbackURL() + "?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid callback, got %d", okResp.StatusCode)
	}

	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("CompletePairing failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CompletePairing did not wake up immediately from loopback callback")
	}
	if gotAuthCode != "mfac_instant_code_123" {
		t.Fatalf("expected authCode forwarded to /token, got %q", gotAuthCode)
	}
	binding, err := store.LoadBinding()
	if err != nil || binding.DeviceID != "brd_loopback_1" {
		t.Fatalf("expected persisted binding brd_loopback_1, got %+v err=%v", binding, err)
	}
}
