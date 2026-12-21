package outbound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"
)

func setAllowedPrivateMCPHosts(t *testing.T, value string) {
	t.Helper()
	prev := config.Cfg.AllowedPrivateMCPHosts
	config.Cfg.AllowedPrivateMCPHosts = value
	t.Cleanup(func() { config.Cfg.AllowedPrivateMCPHosts = prev })
}

func TestMCPPrivateEgressUsesIndependentAllowlist(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	setAllowedPrivateMCPHosts(t, "")
	// 旧的统一变量不应再放行 MCP。
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	for _, raw := range []string{"http://127.0.0.1/mcp", "https://127.0.0.1/mcp", "https://169.254.169.254/mcp", "https://[::1]/mcp", "https://100.64.0.1/mcp"} {
		if _, err := ValidateMCPURL(t.Context(), raw); err == nil {
			t.Fatalf("MCP accepted private target %s without MCP allowlist", raw)
		}
	}
	// 普通上游白名单不影响、也不放行 MCP。
	setAllowedPrivateUpstreamHosts(t, "127.0.0.1")
	if _, err := ValidateMCPURL(t.Context(), "http://127.0.0.1/mcp"); err == nil {
		t.Fatal("普通上游白名单不应放行 MCP")
	}
	// MCP 独立白名单生效且不影响普通上游。
	setAllowedPrivateUpstreamHosts(t, "")
	setAllowedPrivateMCPHosts(t, "127.0.0.1")
	if _, err := ValidateMCPURL(t.Context(), "http://127.0.0.1/mcp"); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateOutboundURL("http://127.0.0.1/mcp"); err == nil {
		t.Fatal("MCP 白名单不应放行普通上游")
	}
	if allowedPrivateMCPHost("127.0.0.1.example.com") {
		t.Fatal("MCP allowlist accepted a suffix match")
	}
}

func TestMCPAllowlistSupportsHostPortAndIPv6(t *testing.T) {
	setAllowedPrivateMCPHosts(t, "[::1]:8080,mcp.internal")
	if !allowedPrivateMCPHost("[::1]:8080") {
		t.Fatal("MCP allowlist should match IPv6 host:port")
	}
	if allowedPrivateMCPHost("[::1]:9090") {
		t.Fatal("MCP allowlist must enforce exact port for host:port entries")
	}
	if !allowedPrivateMCPHost("mcp.internal:443") {
		t.Fatal("host-only MCP allowlist should match default TLS port")
	}
	if _, err := ValidateMCPURL(t.Context(), "http://[::1]:8080/mcp"); err != nil {
		t.Fatalf("allowed IPv6 MCP target rejected: %v", err)
	}
	if _, err := ValidateMCPURL(t.Context(), "http://[::1]:9090/mcp"); err == nil {
		t.Fatal("unlisted IPv6 port must be rejected")
	}
}

func TestMCPTransportIgnoresProxyAndRejectsRedirect(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	setAllowedPrivateMCPHosts(t, "127.0.0.1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	transport := newMCPTransport()
	defer transport.CloseIdleConnections()
	if transport.Proxy != nil {
		t.Fatal("MCP must not use environment proxy resolution")
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/private", http.StatusTemporaryRedirect)
	}))
	defer remote.Close()
	pool := NewPool()
	defer pool.Close()
	client := pool.MCPHTTPClient(time.Second)
	client.Transport = transport
	if _, err := client.Get(remote.URL); err == nil {
		t.Fatal("MCP followed a redirect")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := transport.DialContext(ctx, "tcp", "127.0.0.1:1"); err == nil {
		t.Fatal("MCP dial ignored cancellation")
	}
}
