package canvas

import (
	"crypto/tls"
	"net/http"
	"testing"

	"mfncanvas/internal/platform/config"
)

func TestCanvasRealtimeOriginAllowed(t *testing.T) {
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })
	config.Cfg.PublicBaseURL = ""
	config.Cfg.TrustedProxies = ""

	same := httptestRequest("https://app.example/canvas", "app.example")
	if !canvasRealtimeOriginAllowed(same) {
		t.Fatal("same origin must be allowed")
	}
	sameDefaultPort := httptestRequest("https://app.example:443", "app.example")
	if !canvasRealtimeOriginAllowed(sameDefaultPort) {
		t.Fatal("same origin with default https port must be allowed")
	}
	// 严格校验 scheme：HTTPS 站点必须拒绝 http:// 降级 Origin 及非 http(s) 协议。
	downgraded := httptestRequest("http://app.example", "app.example")
	if canvasRealtimeOriginAllowed(downgraded) {
		t.Fatal("http downgrade origin on https request must be rejected")
	}
	wrongPort := httptestRequest("https://app.example:8443", "app.example")
	if canvasRealtimeOriginAllowed(wrongPort) {
		t.Fatal("mismatched port origin must be rejected")
	}
	nonHTTP := httptestRequest("ftp://app.example", "app.example")
	if canvasRealtimeOriginAllowed(nonHTTP) {
		t.Fatal("non-http(s) origin scheme must be rejected")
	}
	empty := httptestRequest("", "app.example")
	if canvasRealtimeOriginAllowed(empty) {
		t.Fatal("empty origin must be rejected")
	}
	nullOrigin := httptestRequest("null", "app.example")
	if canvasRealtimeOriginAllowed(nullOrigin) {
		t.Fatal("null origin must be rejected")
	}
	cross := httptestRequest("https://evil.example", "app.example")
	if canvasRealtimeOriginAllowed(cross) {
		t.Fatal("cross origin must be rejected")
	}

	// TLS 直连请求：拒绝 http 降级，放行 https 同源。
	tlsReq, _ := http.NewRequest(http.MethodGet, "/api/v1/canvas-projects/demo/realtime", nil)
	tlsReq.Host = "app.example"
	tlsReq.TLS = &tls.ConnectionState{}
	tlsReq.Header.Set("Origin", "http://app.example")
	if canvasRealtimeOriginAllowed(tlsReq) {
		t.Fatal("http origin on TLS request must be rejected")
	}
	tlsReq.Header.Set("Origin", "https://app.example")
	if !canvasRealtimeOriginAllowed(tlsReq) {
		t.Fatal("https origin on TLS request must be allowed")
	}

	// 反向代理 TLS 终结：仅当直连地址在 TRUSTED_PROXIES 中时才采信 X-Forwarded-Proto: https。
	config.Cfg.TrustedProxies = "10.0.0.0/8"
	proxyReq, _ := http.NewRequest(http.MethodGet, "http://app.example/api/v1/canvas-projects/demo/realtime", nil)
	proxyReq.Host = "app.example"
	proxyReq.RemoteAddr = "10.0.0.5:4321"
	proxyReq.Header.Set("X-Forwarded-Proto", "https")
	proxyReq.Header.Set("Origin", "http://app.example")
	if canvasRealtimeOriginAllowed(proxyReq) {
		t.Fatal("http origin behind https trusted proxy must be rejected")
	}
	proxyReq.Header.Set("Origin", "https://app.example")
	if !canvasRealtimeOriginAllowed(proxyReq) {
		t.Fatal("https origin behind https trusted proxy must be allowed")
	}

	// 非可信直连伪造 X-Forwarded-Proto: https 时不采信，仍按明文 http 处理。
	untrustedReq, _ := http.NewRequest(http.MethodGet, "http://app.example/api/v1/canvas-projects/demo/realtime", nil)
	untrustedReq.Host = "app.example"
	untrustedReq.RemoteAddr = "203.0.113.10:4321"
	untrustedReq.Header.Set("X-Forwarded-Proto", "https")
	untrustedReq.Header.Set("Origin", "https://app.example")
	if canvasRealtimeOriginAllowed(untrustedReq) {
		t.Fatal("spoofed X-Forwarded-Proto from untrusted peer must not upgrade scheme")
	}
}

func httptestRequest(origin, host string) *http.Request {
	req, _ := http.NewRequest(http.MethodGet, "https://"+host+"/api/v1/canvas-projects/demo/realtime", nil)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req
}
