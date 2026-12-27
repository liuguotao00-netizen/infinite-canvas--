package sms

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/outbound"
)

func TestOutboundAliyunHTTPClientEnforcesOutboundSSRFPolicy(t *testing.T) {
	pool := outbound.NewPool()
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	adapter := &outboundAliyunHTTPClient{
		ctx:    ctx,
		client: pool.OutboundHTTPClient(2 * time.Second),
	}

	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:8080/internal", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 即使 SDK 传入裸 http.Transport，也必须被忽略并由 platform/outbound 拦截回环地址。
	resp, callErr := adapter.Call(req, &http.Transport{})
	if resp != nil {
		_ = resp.Body.Close()
	}
	if callErr == nil || !strings.Contains(callErr.Error(), "不允许访问") {
		t.Fatalf("expected outbound SSRF rejection for loopback URL, got err=%v", callErr)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOutboundAliyunHTTPClientRejectsNilRequestAndPropagatesContext(t *testing.T) {
	pool := outbound.NewPool()
	defer pool.Close()

	adapter := &outboundAliyunHTTPClient{
		ctx:    context.Background(),
		client: pool.OutboundHTTPClient(time.Second),
	}
	if resp, err := adapter.Call(nil, nil); resp != nil || err == nil || !strings.Contains(err.Error(), "短信请求无效") {
		t.Fatalf("nil request = (%v, %v), want invalid request error", resp, err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	var seenCtx context.Context
	var seenUA string
	canceledAdapter := &outboundAliyunHTTPClient{
		ctx: canceledCtx,
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				seenCtx = r.Context()
				seenUA = r.Header.Get("User-Agent")
				return nil, r.Context().Err()
			}),
		},
	}
	req, err := http.NewRequest(http.MethodGet, "https://dysmsapi.aliyuncs.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, callErr := canceledAdapter.Call(req, &http.Transport{})
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(callErr, context.Canceled) || seenCtx != canceledCtx || seenUA == "" {
		t.Fatalf("canceled ctx call = (err=%v, ctxMatch=%v, ua=%q)", callErr, seenCtx == canceledCtx, seenUA)
	}
}

func TestSendContextRejectsUnknownProviderAndRespectsCanceledContext(t *testing.T) {
	pool := outbound.NewPool()
	defer pool.Close()

	for _, provider := range []string{"", "   ", "custom-sms", "aws-sns"} {
		_, err := SendContext(context.Background(), pool, provider, settingsdto.SmsVendorSetting{}, "13800138000", "TPL_1", "123456")
		if err == nil || !strings.Contains(err.Error(), "不支持的短信厂商") {
			t.Fatalf("provider=%q expected unsupported error, got %v", provider, err)
		}
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, provider := range []string{"aliyun", " ALIYUN ", "tencent", " Tencent "} {
		_, err := SendContext(canceledCtx, pool, provider, settingsdto.SmsVendorSetting{
			AccessKeyID:     "ak",
			AccessKeySecret: "sk",
			SignName:        "测试签名",
			SDKAppID:        "1400000001",
		}, "13800138000", "TPL_1", "123456")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("provider=%q with canceled ctx got %v, want context.Canceled", provider, err)
		}
	}
}

func TestSmsTimeoutFromContext(t *testing.T) {
	if got := smsTimeoutFromContext(context.Background()); got != defaultSMSSendTimeout {
		t.Fatalf("no deadline timeout = %v, want %v", got, defaultSMSSendTimeout)
	}

	shortCtx, shortCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shortCancel()
	if got := smsTimeoutFromContext(shortCtx); got <= 0 || got > 2*time.Second {
		t.Fatalf("short deadline timeout = %v, want within (0, 2s]", got)
	}

	longCtx, longCancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer longCancel()
	if got := smsTimeoutFromContext(longCtx); got != defaultSMSSendTimeout {
		t.Fatalf("long deadline timeout = %v, want capped %v", got, defaultSMSSendTimeout)
	}
}

func TestHumanizeSendError(t *testing.T) {
	if got := humanizeSendError(nil); got != nil {
		t.Fatalf("humanizeSendError(nil) = %v, want nil", got)
	}
	cases := []struct {
		raw  string
		want string
	}{
		{"Code: InvalidAccessKeyId.Inactive", "已禁用"},
		{"Code: InvalidAccessKeyId.NotFound", "不存在"},
		{"Code: SignatureDoesNotMatch", "Secret 错误"},
		{"Code: isv.BUSINESS_LIMIT_CONTROL", "流控"},
		{"Code: isv.SMS_TEMPLATE_ILLEGAL", "短信模板"},
		{"Code: InvalidTemplateCode", "短信模板"},
		{"Code: isv.SMS_SIGNATURE_ILLEGAL", "短信签名"},
		{"Code: InvalidSignName", "短信签名"},
		{"raw upstream failure", "raw upstream failure"},
	}
	for _, tc := range cases {
		got := humanizeSendError(errors.New(tc.raw))
		if got == nil || !strings.Contains(got.Error(), tc.want) {
			t.Fatalf("humanizeSendError(%q) = %v, want substring %q", tc.raw, got, tc.want)
		}
	}
}
