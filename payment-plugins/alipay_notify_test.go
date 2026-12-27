package paymentplugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func generateTestAlipayKeyPair(t *testing.T) (privPEM string, pubPEM string, privKey *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privBytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pubBytes, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privBytes}))
	pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubBytes}))
	return privPEM, pubPEM, key
}

func TestAlipayVerifyNotificationReplayTimeWindow(t *testing.T) {
	privPEM, pubPEM, privKey := generateTestAlipayKeyPair(t)
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, alipayCSTZone)
	provider := NewAlipayProvider(http.DefaultClient)
	provider.now = func() time.Time { return now }
	cfg := Config{
		"appId":              "2021000000000001",
		"sellerId":           "2088000000000001",
		"merchantPrivateKey": privPEM,
		"alipayPublicKey":    pubPEM,
	}

	buildSignedBody := func(extra map[string]string) []byte {
		values := url.Values{
			"app_id":       {cfg["appId"]},
			"seller_id":    {cfg["sellerId"]},
			"trade_status": {"TRADE_SUCCESS"},
			"out_trade_no": {"ORD-ALIPAY-1"},
			"trade_no":     {"202612240001"},
			"total_amount": {"12.34"},
			"notify_id":    {"notify-1"},
			"sign_type":    {"RSA2"},
		}
		for k, v := range extra {
			if v == "" {
				values.Del(k)
			} else {
				values.Set(k, v)
			}
		}
		verifyValues := cloneURLValues(values)
		verifyValues.Del("sign")
		verifyValues.Del("sign_type")
		sig, err := rsaSHA256Sign(privKey, []byte(canonicalAlipayParams(verifyValues)))
		if err != nil {
			t.Fatal(err)
		}
		values.Set("sign", sig)
		return []byte(values.Encode())
	}

	// 1. 合法时间窗内（±15 分钟）验签通过。
	okBody := buildSignedBody(map[string]string{
		"notify_time": now.Add(-5 * time.Minute).Format("2006-01-02 15:04:05"),
		"gmt_payment": now.Add(-6 * time.Minute).Format("2006-01-02 15:04:05"),
	})
	notice, err := provider.VerifyNotification(context.Background(), cfg, nil, okBody)
	if err != nil {
		t.Fatalf("valid notification rejected: %v", err)
	}
	if notice.Result.MerchantOrderNo != "ORD-ALIPAY-1" || notice.Result.AmountFen != 1234 {
		t.Fatalf("unexpected notice: %+v", notice)
	}

	// 2. 超过 15 分钟旧通知必须被防重放窗口拒绝。
	staleBody := buildSignedBody(map[string]string{
		"notify_time": now.Add(-20 * time.Minute).Format("2006-01-02 15:04:05"),
		"gmt_payment": now.Add(-20 * time.Minute).Format("2006-01-02 15:04:05"),
	})
	if _, err := provider.VerifyNotification(context.Background(), cfg, nil, staleBody); err == nil || !strings.Contains(err.Error(), "时间") {
		t.Fatalf("stale alipay notification must be rejected: %v", err)
	}

	// 3. 未来超过 15 分钟的通知必须被拒绝。
	futureBody := buildSignedBody(map[string]string{
		"notify_time": now.Add(20 * time.Minute).Format("2006-01-02 15:04:05"),
	})
	if _, err := provider.VerifyNotification(context.Background(), cfg, nil, futureBody); err == nil || !strings.Contains(err.Error(), "时间") {
		t.Fatalf("future alipay notification must be rejected: %v", err)
	}

	// 4. 缺失 notify_time 与 gmt_payment 必须被拒绝。
	missingBody := buildSignedBody(map[string]string{})
	if _, err := provider.VerifyNotification(context.Background(), cfg, nil, missingBody); err == nil || !strings.Contains(err.Error(), "时间") {
		t.Fatalf("alipay notification without timestamp must be rejected: %v", err)
	}

	// 5. MED-05：验签通过的非成功终态通知（TRADE_CLOSED）与待支付通知（WAIT_BUYER_PAY）
	// 必须正常返回 Paid=false 结果供宿主留痕并应答 200 success，避免返回 400 触发支付宝重试风暴。
	closedBody := buildSignedBody(map[string]string{
		"trade_status": "TRADE_CLOSED",
		"notify_time":  now.Add(-2 * time.Minute).Format("2006-01-02 15:04:05"),
		"notify_id":    "notify-closed-1",
	})
	closedNotice, err := provider.VerifyNotification(context.Background(), cfg, nil, closedBody)
	if err != nil {
		t.Fatalf("verified TRADE_CLOSED notification must not error: %v", err)
	}
	if closedNotice.Paid || !closedNotice.Closed || closedNotice.ProviderStatus != "TRADE_CLOSED" || closedNotice.MerchantOrderNo != "ORD-ALIPAY-1" {
		t.Fatalf("unexpected TRADE_CLOSED notice: %+v", closedNotice)
	}

	waitBody := buildSignedBody(map[string]string{
		"trade_status": "WAIT_BUYER_PAY",
		"notify_time":  now.Add(-1 * time.Minute).Format("2006-01-02 15:04:05"),
		"notify_id":    "notify-wait-1",
	})
	waitNotice, err := provider.VerifyNotification(context.Background(), cfg, nil, waitBody)
	if err != nil {
		t.Fatalf("verified WAIT_BUYER_PAY notification must not error: %v", err)
	}
	if waitNotice.Paid || waitNotice.Closed || waitNotice.ProviderStatus != "WAIT_BUYER_PAY" {
		t.Fatalf("unexpected WAIT_BUYER_PAY notice: %+v", waitNotice)
	}

	// 6. 未知非法状态与商户不匹配仍必须拒绝。
	bogusBody := buildSignedBody(map[string]string{
		"trade_status": "UNKNOWN_STATE",
		"notify_time":  now.Format("2006-01-02 15:04:05"),
	})
	if _, err := provider.VerifyNotification(context.Background(), cfg, nil, bogusBody); err == nil {
		t.Fatal("unknown trade_status must be rejected")
	}
	wrongSeller := buildSignedBody(map[string]string{
		"seller_id":   "2088999999999999",
		"notify_time": now.Format("2006-01-02 15:04:05"),
	})
	if _, err := provider.VerifyNotification(context.Background(), cfg, nil, wrongSeller); err == nil {
		t.Fatal("mismatched seller_id must be rejected")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

// REG-H-07：支付宝返回 20000 / ISP.* / ACQ.SYSTEM_ERROR / SYSTEM_ERROR 必须标为 Temporary=true（且 sub_code 为空回落 code），
// 经 RunRPC 透传 temporary=true 避免宿主误关单退库存；确定性业务拒绝保持 Temporary=false。
func TestAlipayCallJSONClassifiesTransientErrorCodes(t *testing.T) {
	privPEM, pubPEM, privKey := generateTestAlipayKeyPair(t)
	cfg := Config{
		"appId":              "2021000000000001",
		"sellerId":           "2088000000000001",
		"merchantPrivateKey": privPEM,
		"alipayPublicKey":    pubPEM,
	}

	makeSignedResponse := func(t *testing.T, method string, payload map[string]string) []byte {
		t.Helper()
		rawNode, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		sig, err := rsaSHA256Sign(privKey, rawNode)
		if err != nil {
			t.Fatal(err)
		}
		responseKey := strings.ReplaceAll(method, ".", "_") + "_response"
		body, err := json.Marshal(map[string]any{
			responseKey: json.RawMessage(rawNode),
			"sign":      sig,
		})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}

	cases := []struct {
		name          string
		code          string
		subCode       string
		wantCode      string
		wantTemporary bool
	}{
		{name: "20000 empty sub_code falls back to 20000", code: "20000", subCode: "", wantCode: "20000", wantTemporary: true},
		{name: "20000 isp.unknow-error", code: "20000", subCode: "isp.unknow-error", wantCode: "isp.unknow-error", wantTemporary: true},
		{name: "40004 ISP.UNKNOWN", code: "40004", subCode: "ISP.UNKNOWN", wantCode: "ISP.UNKNOWN", wantTemporary: true},
		{name: "40004 ACQ.SYSTEM_ERROR", code: "40004", subCode: "ACQ.SYSTEM_ERROR", wantCode: "ACQ.SYSTEM_ERROR", wantTemporary: true},
		{name: "40004 SYSTEM_ERROR", code: "40004", subCode: "SYSTEM_ERROR", wantCode: "SYSTEM_ERROR", wantTemporary: true},
		{name: "40004 ACQ.INVALID_PARAMETER definitive", code: "40004", subCode: "ACQ.INVALID_PARAMETER", wantCode: "ACQ.INVALID_PARAMETER", wantTemporary: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			respBody := makeSignedResponse(t, "alipay.trade.query", map[string]string{
				"code":     tc.code,
				"msg":      "Service Currently Unavailable",
				"sub_code": tc.subCode,
			})
			client := &http.Client{
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body:       io.NopCloser(bytes.NewReader(respBody)),
						Request:    req,
					}, nil
				}),
			}
			provider := NewAlipayProvider(client)
			_, err := provider.QueryOrder(context.Background(), cfg, QueryRequest{MerchantOrderNo: "mch-transient-1"})
			var providerErr *ProviderError
			if !errors.As(err, &providerErr) {
				t.Fatalf("expected *ProviderError, got %#v", err)
			}
			if providerErr.Code != tc.wantCode || providerErr.Temporary != tc.wantTemporary {
				t.Fatalf("providerErr = %+v, want Code=%q Temporary=%v", providerErr, tc.wantCode, tc.wantTemporary)
			}

			// 验证经 RunRPC 编码后 temporary 标志准确透传给宿主。
			reqBytes, err := json.Marshal(map[string]any{
				"version":   rpcVersion,
				"operation": "query_order",
				"config":    cfg,
				"request":   QueryRequest{MerchantOrderNo: "mch-transient-1"},
			})
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := RunRPC(provider, bytes.NewReader(reqBytes), &out); err != nil {
				t.Fatalf("RunRPC: %v", err)
			}
			var rpcResp struct {
				OK        bool   `json:"ok"`
				Code      string `json:"code"`
				Temporary bool   `json:"temporary"`
			}
			if err := json.Unmarshal(out.Bytes(), &rpcResp); err != nil {
				t.Fatalf("decode rpc response %q: %v", out.String(), err)
			}
			if rpcResp.OK || rpcResp.Code != tc.wantCode || rpcResp.Temporary != tc.wantTemporary {
				t.Fatalf("rpcResp = %+v, want ok=false code=%q temporary=%v", rpcResp, tc.wantCode, tc.wantTemporary)
			}
		})
	}
}
