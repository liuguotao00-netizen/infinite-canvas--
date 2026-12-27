package paymentplugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWeChatVerifyMessageRejectsStaleTimestamp(t *testing.T) {
	provider := NewWeChatProvider(http.DefaultClient, "https://api.mch.weixin.qq.com")
	provider.now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }
	config := Config{"wechatPayPublicKeyId": "serial-1"}
	oldTimestamp := strconv.FormatInt(provider.now().Add(-10*time.Minute).Unix(), 10)
	headers := http.Header{}
	headers.Set("Wechatpay-Timestamp", oldTimestamp)
	headers.Set("Wechatpay-Nonce", "nonce")
	headers.Set("Wechatpay-Signature", "signature")
	headers.Set("Wechatpay-Serial", "serial-1")
	err := provider.verifyMessage(config, headers, []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "时间戳") {
		t.Fatalf("stale notification must be rejected by time window: %v", err)
	}
	futureTimestamp := strconv.FormatInt(provider.now().Add(10*time.Minute).Unix(), 10)
	headers.Set("Wechatpay-Timestamp", futureTimestamp)
	err = provider.verifyMessage(config, headers, []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "时间戳") {
		t.Fatalf("future notification must be rejected by time window: %v", err)
	}
}

func TestWeChatQueryOrderVerifiesPlatformResponseSignature(t *testing.T) {
	mchPrivPEM, _, _ := generateTestAlipayKeyPair(t)
	_, platPubPEM, platPrivKey := generateTestAlipayKeyPair(t)
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	cfg := Config{
		"appId":                "wx-app-1",
		"mchId":                "1900000109",
		"merchantSerialNo":     "mch-serial-1",
		"merchantPrivateKey":   mchPrivPEM,
		"apiV3Key":             "12345678901234567890123456789012",
		"wechatPayPublicKeyId": "PUB_KEY_ID_WX",
		"wechatPayPublicKey":   platPubPEM,
	}
	body := `{"appid":"wx-app-1","mchid":"1900000109","out_trade_no":"ORD-WX-1","transaction_id":"4200001","trade_state":"SUCCESS","success_time":"2026-12-24T10:00:00+08:00","amount":{"total":990,"currency":"CNY"}}`

	signHeaders := func(w http.ResponseWriter, ts string, nonce string, serial string, payload string, tamper bool) {
		msg := ts + "\n" + nonce + "\n" + payload + "\n"
		sig, err := rsaSHA256Sign(platPrivKey, []byte(msg))
		if err != nil {
			t.Fatal(err)
		}
		if tamper {
			sig = "AAAA" + sig[4:]
		}
		w.Header().Set("Wechatpay-Timestamp", ts)
		w.Header().Set("Wechatpay-Nonce", nonce)
		w.Header().Set("Wechatpay-Serial", serial)
		w.Header().Set("Wechatpay-Signature", sig)
	}

	t.Run("合法平台应答签名通过查单", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			signHeaders(w, strconv.FormatInt(now.Unix(), 10), "nonce-ok", "PUB_KEY_ID_WX", body, false)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()
		provider := NewWeChatProvider(server.Client(), server.URL)
		provider.now = func() time.Time { return now }
		result, err := provider.QueryOrder(context.Background(), cfg, QueryRequest{MerchantOrderNo: "ORD-WX-1"})
		if err != nil {
			t.Fatalf("QueryOrder with valid signature failed: %v", err)
		}
		if !result.Paid || result.ProviderTradeNo != "4200001" || result.AmountFen != 990 || result.Currency != "CNY" {
			t.Fatalf("unexpected QueryOrder result: %+v", result)
		}
	})

	t.Run("缺失平台应答签名头拒绝入账", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		defer server.Close()
		provider := NewWeChatProvider(server.Client(), server.URL)
		provider.now = func() time.Time { return now }
		if _, err := provider.QueryOrder(context.Background(), cfg, QueryRequest{MerchantOrderNo: "ORD-WX-1"}); err == nil || !strings.Contains(err.Error(), "验签") {
			t.Fatalf("unsigned QueryOrder response must be rejected, got %v", err)
		}
	})

	t.Run("伪造签名或公钥不匹配或过期时间戳均拒绝", func(t *testing.T) {
		badCases := []struct {
			name   string
			ts     string
			serial string
			tamper bool
		}{
			{"tampered signature", strconv.FormatInt(now.Unix(), 10), "PUB_KEY_ID_WX", true},
			{"wrong serial", strconv.FormatInt(now.Unix(), 10), "PUB_KEY_OTHER", false},
			{"expired timestamp", strconv.FormatInt(now.Add(-10*time.Minute).Unix(), 10), "PUB_KEY_ID_WX", false},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					signHeaders(w, tc.ts, "nonce-bad", tc.serial, body, tc.tamper)
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(body))
				}))
				defer server.Close()
				provider := NewWeChatProvider(server.Client(), server.URL)
				provider.now = func() time.Time { return now }
				if _, err := provider.QueryOrder(context.Background(), cfg, QueryRequest{MerchantOrderNo: "ORD-WX-1"}); err == nil || !strings.Contains(err.Error(), "验签") {
					t.Fatalf("%s must fail signature verification, got %v", tc.name, err)
				}
			})
		}
	})
}

type failingEntropyReader struct{}

func (failingEntropyReader) Read([]byte) (int, error) {
	return 0, errors.New("entropy unavailable")
}

func TestRandomHexReturnsErrorOnEntropyFailure(t *testing.T) {
	got, err := randomHexFrom(failingEntropyReader{}, 16)
	if err == nil || got != "" {
		t.Fatalf("randomHexFrom must fail closed on entropy error, got=%q err=%v", got, err)
	}
}
