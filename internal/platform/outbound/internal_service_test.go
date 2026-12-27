package outbound

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// TestInternalClientBlocksRedirectAndProxy 验证 NewInternalServiceClient：
// 1) 禁止自动跟随任何 3xx 重定向（不向跳转目标发请求）；
// 2) 忽略 HTTP_PROXY/HTTPS_PROXY 环境变量，防止携带内部鉴权令牌的请求泄漏至外部代理。
func TestInternalClientBlocksRedirectAndProxy(t *testing.T) {
	var targetHits atomic.Int32
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL+"/secret", http.StatusFound)
	}))
	defer redirector.Close()

	var proxyHits atomic.Int32
	fakeProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer fakeProxy.Close()

	var directHits atomic.Int32
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer directServer.Close()

	t.Setenv("HTTP_PROXY", fakeProxy.URL)
	t.Setenv("HTTPS_PROXY", fakeProxy.URL)
	t.Setenv("NO_PROXY", "")

	client := NewInternalServiceClient()

	// 1. 遇到 302 重定向必须被 CheckRedirect 拦截，绝不访问跳转目标。
	resp, err := client.Get(redirector.URL + "/run")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected internal service client to block redirects")
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target must not be contacted, hits=%d", targetHits.Load())
	}

	// 2. 即使配置了全局 HTTP_PROXY/HTTPS_PROXY 且未设 NO_PROXY，也必须直连目标而不经代理。
	req, err := http.NewRequest(http.MethodGet, directServer.URL+"/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret-internal-runner-token")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("direct internal request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("direct status = %d, want 200", resp.StatusCode)
	}
	if directHits.Load() != 1 {
		t.Fatalf("direct server hits = %d, want 1", directHits.Load())
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("internal client must never route through env proxy, proxyHits=%d", proxyHits.Load())
	}
}
