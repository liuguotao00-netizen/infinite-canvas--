package paymentplugins

import (
	"net/http"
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
