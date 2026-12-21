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
