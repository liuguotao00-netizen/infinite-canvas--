package payment

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPaymentNotifyRejectsOversizedBodyWithMaxBytesReader(t *testing.T) {
	acceptCalled := false
	endpoints := Endpoints{
		PaymentUseCases: PaymentUseCases{
			PaymentNotificationResponse: func(providerID string, success bool) (int, string, string) {
				if success {
					return 204, "", ""
				}
				return 400, "text/plain", "failure"
			},
			AcceptPaymentNotification: func(ctx context.Context, providerID, configID string, headers http.Header, rawBody []byte) error {
				acceptCalled = true
				return nil
			},
		},
	}
	body := strings.NewReader(strings.Repeat("x", (1<<20)+128))
	request := httptest.NewRequest(http.MethodPost, "/api/payments/notify/wechat-native/cfg-1", body)
	recorder := httptest.NewRecorder()
	endpoints.PaymentNotify(recorder, request, "wechat-native", "cfg-1")
	if acceptCalled {
		t.Fatal("oversized notification body must not reach verification/acceptance")
	}
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPaymentNotifyGETPassesRawQueryAndEnforcesSizeLimit(t *testing.T) {
	var capturedBody string
	endpoints := Endpoints{
		PaymentUseCases: PaymentUseCases{
			PaymentNotificationResponse: func(providerID string, success bool) (int, string, string) {
				if success {
					return 200, "text/plain", "success"
				}
				return 400, "text/plain", "failure"
			},
			AcceptPaymentNotification: func(ctx context.Context, providerID, configID string, headers http.Header, rawBody []byte) error {
				capturedBody = string(rawBody)
				return nil
			},
		},
	}

	rawQuery := "pid=1001&trade_no=T123&out_trade_no=ORD1&trade_status=TRADE_SUCCESS&money=9.90&sign=abc"
	req := httptest.NewRequest(http.MethodGet, "/api/payments/notify/epay/cfg-1?"+rawQuery, nil)
	rec := httptest.NewRecorder()
	endpoints.PaymentNotify(rec, req, "epay", "cfg-1")
	if rec.Code != http.StatusOK || rec.Body.String() != "success" {
		t.Fatalf("GET notify status=%d body=%q", rec.Code, rec.Body.String())
	}
	if capturedBody != rawQuery {
		t.Fatalf("captured GET rawBody = %q, want %q", capturedBody, rawQuery)
	}

	// 超长 RawQuery（>1 MiB）直接拒收，不进入验签。
	capturedBody = ""
	tooLongQuery := "data=" + strings.Repeat("a", (1<<20)+64)
	longReq := httptest.NewRequest(http.MethodGet, "/api/payments/notify/epay/cfg-1?"+tooLongQuery, nil)
	longRec := httptest.NewRecorder()
	endpoints.PaymentNotify(longRec, longReq, "epay", "cfg-1")
	if longRec.Code != http.StatusBadRequest || capturedBody != "" {
		t.Fatalf("oversized GET notify should be rejected: status=%d captured=%q", longRec.Code, capturedBody)
	}
}
