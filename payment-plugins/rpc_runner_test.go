package paymentplugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type stubRPCProvider struct {
	createErr error
	queryErr  error
}

func (s *stubRPCProvider) Descriptor() Descriptor      { return Descriptor{ID: "stub"} }
func (s *stubRPCProvider) ValidateConfig(Config) error { return nil }
func (s *stubRPCProvider) CreateOrder(context.Context, Config, CreateRequest) (Checkout, error) {
	return Checkout{}, s.createErr
}
func (s *stubRPCProvider) QueryOrder(context.Context, Config, QueryRequest) (Result, error) {
	return Result{}, s.queryErr
}
func (s *stubRPCProvider) CloseOrder(context.Context, Config, CloseRequest) (Result, error) {
	return Result{}, nil
}
func (s *stubRPCProvider) VerifyNotification(context.Context, Config, http.Header, []byte) (Notification, error) {
	return Notification{}, nil
}
func (s *stubRPCProvider) DownloadTradeBill(context.Context, Config, time.Time) ([]BillRecord, error) {
	return nil, nil
}

func TestRunRPCPropagatesTemporaryFlagForTransientFailures(t *testing.T) {
	cases := []struct {
		name          string
		err           error
		wantCode      string
		wantTemporary bool
	}{
		{
			name:          "explicit temporary ProviderError",
			err:           &ProviderError{Code: "wechat_transport_error", Message: "网络超时", Temporary: true},
			wantCode:      "wechat_transport_error",
			wantTemporary: true,
		},
		{
			name:          "temporary ProviderError with empty code",
			err:           &ProviderError{Message: "网关抖动", Temporary: true},
			wantCode:      "provider_error",
			wantTemporary: true,
		},
		{
			name:          "raw context deadline exceeded",
			err:           context.DeadlineExceeded,
			wantCode:      "provider_error",
			wantTemporary: true,
		},
		{
			name:          "raw unexpected EOF connection drop",
			err:           io.ErrUnexpectedEOF,
			wantCode:      "provider_error",
			wantTemporary: true,
		},
		{
			name:          "definitive business rejection",
			err:           &ProviderError{Code: "INVALID_REQUEST", Message: "参数错误", Temporary: false},
			wantCode:      "INVALID_REQUEST",
			wantTemporary: false,
		},
		{
			name:          "definitive plain error",
			err:           errors.New("配置缺失"),
			wantCode:      "provider_error",
			wantTemporary: false,
		},
	}

	reqBody := `{"version":"yingce.payment/v1","operation":"create_order","request":{"MerchantOrderNo":"m1","AmountFen":100,"Currency":"CNY"}}`
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := RunRPC(&stubRPCProvider{createErr: tc.err}, strings.NewReader(reqBody), &out); err != nil {
				t.Fatalf("RunRPC: %v", err)
			}
			var resp struct {
				OK        bool   `json:"ok"`
				Code      string `json:"code"`
				Message   string `json:"message"`
				Temporary bool   `json:"temporary"`
			}
			if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal response %q: %v", out.String(), err)
			}
			if resp.OK || resp.Code != tc.wantCode || resp.Temporary != tc.wantTemporary {
				t.Fatalf("resp = %+v, want ok=false code=%q temporary=%v", resp, tc.wantCode, tc.wantTemporary)
			}
		})
	}
}

func TestWeChatCreateOrder5xxEncodesTemporaryTrueViaRunRPC(t *testing.T) {
	privPEM, pubPEM, _ := generateTestAlipayKeyPair(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":"SYSTEM_ERROR","message":"upstream busy"}`))
	}))
	defer server.Close()

	provider := NewWeChatProvider(server.Client(), server.URL)
	cfg := Config{
		"appId":                "wx-app",
		"mchId":                "1900000109",
		"merchantSerialNo":     "serial-mch",
		"merchantPrivateKey":   privPEM,
		"apiV3Key":             "12345678901234567890123456789012",
		"wechatPayPublicKeyId": "PUB_KEY_ID_1",
		"wechatPayPublicKey":   pubPEM,
	}
	reqBytes, err := json.Marshal(map[string]any{
		"version":   rpcVersion,
		"operation": "create_order",
		"config":    cfg,
		"request": CreateRequest{
			MerchantOrderNo: "mch-wx-503",
			Description:     "算力包",
			AmountFen:       100,
			Currency:        "CNY",
			NotifyURL:       "https://canvas.example.com/api/payments/notify/wechat-native/cfg-1",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RunRPC(provider, bytes.NewReader(reqBytes), &out); err != nil {
		t.Fatalf("RunRPC: %v", err)
	}
	var resp struct {
		OK        bool   `json:"ok"`
		Code      string `json:"code"`
		Temporary bool   `json:"temporary"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	if resp.OK || !resp.Temporary || resp.Code != "SYSTEM_ERROR" {
		t.Fatalf("503 response = %+v, want ok=false temporary=true code=SYSTEM_ERROR", resp)
	}
}

func TestWriteBoundedBillRPCRejectsOversizedPayload(t *testing.T) {
	oversized := strings.Repeat("a", maxTradeBillRPCBytes)
	var out bytes.Buffer
	if err := writeBoundedBillRPC(&out, rpcResponse{OK: true, Data: oversized}); err != nil {
		t.Fatalf("writeBoundedBillRPC: %v", err)
	}
	var resp struct {
		OK      bool   `json:"ok"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal %q: %v", out.String(), err)
	}
	if resp.OK || resp.Code != "bill_too_large" {
		t.Fatalf("resp = %+v, want ok=false code=bill_too_large", resp)
	}
}
