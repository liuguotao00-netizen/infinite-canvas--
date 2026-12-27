package paymentsdk

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestDescriptorConfigFieldsJSONContract(t *testing.T) {
	desc := Descriptor{
		ID:            "alipay-page-pay",
		PluginID:      "official-payment-alipay-page",
		PluginVersion: "1.0.0",
		Name:          "支付宝电脑网站支付",
		Icon:          "brand:alipay",
		CheckoutMode:  "redirect",
		ConfigFields: []ConfigField{
			{
				Name:        "siteOrigin",
				Type:        "url",
				Label:       "服务器公网地址",
				Required:    true,
				Description: "用于生成异步通知地址",
			},
			{
				Name:     "merchantPrivateKey",
				Type:     "textarea",
				Label:    "应用私钥",
				Required: true,
				Secret:   true,
			},
			{
				Name:    "gateway",
				Type:    "url",
				Label:   "支付宝网关",
				Default: "https://openapi.alipay.com/gateway.do",
			},
			{
				Name:    "payTypes",
				Type:    "multiselect",
				Label:   "启用的支付方式",
				Default: "alipay,wxpay",
				Values:  []string{"alipay", "wxpay", "qqpay", "usdt"},
			},
		},
		ExpiryPolicy: ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 3, MaxMinutes: 15},
		MethodsField: "payTypes",
		Methods: []PaymentMethod{
			{ID: "alipay", Name: "支付宝", Icon: "brand:alipay"},
			{ID: "wxpay", Name: "微信支付", Icon: "brand:wechat-pay"},
		},
	}

	raw, err := json.Marshal(desc)
	if err != nil {
		t.Fatalf("marshal descriptor: %v", err)
	}
	for _, key := range []string{`"configFields"`, `"values"`, `"expiryPolicy"`, `"methodsField"`, `"methods"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("expected %s key in JSON: %s", key, raw)
		}
	}
	var decoded Descriptor
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal descriptor: %v", err)
	}
	if !reflect.DeepEqual(decoded.ConfigFields, desc.ConfigFields) {
		t.Fatalf("configFields roundtrip mismatch:\ngot =%+v\nwant=%+v", decoded.ConfigFields, desc.ConfigFields)
	}
	if decoded.ExpiryPolicy != desc.ExpiryPolicy || decoded.MethodsField != desc.MethodsField || !reflect.DeepEqual(decoded.Methods, desc.Methods) {
		t.Fatalf("descriptor metadata roundtrip mismatch:\ngot =%+v\nwant=%+v", decoded, desc)
	}

	emptyRaw, err := json.Marshal(Descriptor{ID: "demo", PluginID: "p", Name: "Demo", Icon: "i", CheckoutMode: "qr_code"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(emptyRaw), `"configFields"`) {
		t.Fatalf("empty configFields should be omitted: %s", emptyRaw)
	}
}

type fakeTimeoutNetError struct{}

func (fakeTimeoutNetError) Error() string   { return "i/o timeout" }
func (fakeTimeoutNetError) Timeout() bool   { return true }
func (fakeTimeoutNetError) Temporary() bool { return true }

func TestTemporaryErrorClassification(t *testing.T) {
	for _, code := range []int{http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		if !IsTemporaryHTTPStatus(code) {
			t.Fatalf("HTTP %d should be classified as temporary", code)
		}
	}
	for _, code := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity} {
		if IsTemporaryHTTPStatus(code) {
			t.Fatalf("HTTP %d should not be classified as temporary", code)
		}
	}

	tempErrors := []error{
		&ProviderError{Code: "timeout", Temporary: true},
		&ProviderError{Code: "wrapped", Temporary: false, Cause: context.DeadlineExceeded},
		context.DeadlineExceeded,
		context.Canceled,
		io.EOF,
		io.ErrUnexpectedEOF,
		syscall.ECONNRESET,
		syscall.ECONNREFUSED,
		syscall.EPIPE,
		syscall.ETIMEDOUT,
		fakeTimeoutNetError{},
	}
	for _, err := range tempErrors {
		if !IsTemporaryError(err) {
			t.Fatalf("expected temporary=true for %v", err)
		}
	}

	definitiveErrors := []error{
		nil,
		&ProviderError{Code: "INVALID_PARAM", Message: "参数错误", Temporary: false},
		errors.New("merchant mismatch"),
		ErrOrderNotFound,
	}
	for _, err := range definitiveErrors {
		if IsTemporaryError(err) {
			t.Fatalf("expected temporary=false for %v", err)
		}
	}
}
