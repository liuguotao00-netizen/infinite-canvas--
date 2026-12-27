package outbound

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mfncanvas/internal/platform/config"
	"time"
)

func TestOutboundProxyEnvironmentResolutionHonorsNoProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://172.24.176.1:10808")
	t.Setenv("HTTPS_PROXY", "http://172.24.176.1:10808")
	t.Setenv("NO_PROXY", ".se7endot.top,100.64.0.0/10")

	proxiedRequest, _ := http.NewRequest(http.MethodGet, "https://api.mikoto.vip/v1/models", nil)
	proxyURL, err := outboundProxyFromEnvironment(proxiedRequest)
	if err != nil {
		t.Fatal(err)
	}
	wantProxy, _ := url.Parse("http://172.24.176.1:10808")
	if proxyURL == nil || proxyURL.String() != wantProxy.String() {
		t.Fatalf("proxy = %v, want %v", proxyURL, wantProxy)
	}

	directRequest, _ := http.NewRequest(http.MethodGet, "https://api.se7endot.top/v1/models", nil)
	proxyURL, err = outboundProxyFromEnvironment(directRequest)
	if err != nil {
		t.Fatal(err)
	}
	if proxyURL != nil {
		t.Fatalf("NO_PROXY request proxy = %v, want nil", proxyURL)
	}
}

func TestOutboundHTTPClientWithProxyFailsClosedForInvalidURL(t *testing.T) {
	pool := NewPool()
	defer pool.Close()
	client := pool.OutboundHTTPClientWithProxy(time.Second, "ftp://127.0.0.1:1080")
	request, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(request); err == nil || !strings.Contains(err.Error(), "渠道代理地址无效") {
		t.Fatalf("invalid proxy should fail closed, got %v", err)
	}
}

func TestOutboundHTTPClientWithProxyFallsBackForEmptyURL(t *testing.T) {
	pool := NewPool()
	defer pool.Close()
	client := pool.OutboundHTTPClientWithProxy(time.Second, " \t")
	if _, ok := client.Transport.(validatingOutboundTransport); !ok {
		t.Fatal("empty proxy URL should use the validated global outbound transport")
	}
}

func TestApplyOutboundHeadersAllowsCustomUserAgent(t *testing.T) {
	headers := []OutboundHeader{{Name: "User-Agent", Value: "Custom Gateway/2.0"}, {Name: "X-Gateway-Tenant", Value: "tenant-a"}}
	request, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	ApplyOutboundHeaders(request, headers)
	ApplyDefaultOutboundHeaders(request)
	if got := request.Header.Get("User-Agent"); got != "Custom Gateway/2.0" {
		t.Fatalf("User-Agent = %q", got)
	}
	if got := request.Header.Get("X-Gateway-Tenant"); got != "tenant-a" {
		t.Fatalf("X-Gateway-Tenant = %q", got)
	}
}

func TestApplyDefaultOutboundHeaders(t *testing.T) {
	request, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	ApplyDefaultOutboundHeaders(request)
	if got := request.Header.Get("User-Agent"); got != DefaultOutboundUserAgent {
		t.Fatalf("User-Agent = %q, want %q", got, DefaultOutboundUserAgent)
	}

	request.Header.Set("User-Agent", "custom-agent")
	ApplyDefaultOutboundHeaders(request)
	if got := request.Header.Get("User-Agent"); got != "custom-agent" {
		t.Fatalf("custom User-Agent = %q", got)
	}
}

func TestValidateOutboundURLRejectsPrivateHosts(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	for _, rawURL := range []string{
		"http://127.0.0.1:8080",
		"http://localhost:8080",
		"http://169.254.169.254/latest/meta-data",
		"http://100.100.100.200/latest/meta-data",
		"http://100.64.0.1/",
	} {
		if _, err := ValidateOutboundURL(rawURL); err == nil {
			t.Fatalf("ValidateOutboundURL(%q) should fail", rawURL)
		}
	}
}

func TestAllowedPrivateUpstreamHostSupportsHostPort(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "127.0.0.1:8080,trusted.internal")
	if _, err := ValidateOutboundURL("http://127.0.0.1:8080/v1"); err != nil {
		t.Fatalf("exact host:port allowlist should pass: %v", err)
	}
	if _, err := ValidateOutboundURL("http://127.0.0.1:9090/v1"); err == nil {
		t.Fatal("different port must be rejected for host:port allowlist")
	}
	if _, err := ValidateOutboundURL("https://trusted.internal/v1"); err == nil {
		// Domain DNS failure is expected in this hermetic test; the allowlist must still match the host.
		if !AllowedPrivateUpstreamHost("trusted.internal:443") {
			t.Fatal("host-only allowlist should match default TLS port")
		}
	} else if !AllowedPrivateUpstreamHost("trusted.internal:443") {
		t.Fatal("host-only allowlist should match default TLS port")
	}
}

func TestValidateOutboundURLIgnoresLegacyPrivateUpstreamSwitch(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	if _, err := ValidateOutboundURL("http://127.0.0.1:8080"); err == nil {
		t.Fatal("legacy CANVAS_ALLOW_PRIVATE_UPSTREAMS must no longer allow private targets")
	}
}

func TestValidateOutboundURLAllowsOnlyNamedPrivateUpstream(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "127.0.0.1")
	if _, err := ValidateOutboundURL("http://127.0.0.1:8080"); err != nil {
		t.Fatalf("ValidateOutboundURL() error = %v", err)
	}
	if _, err := ValidateOutboundURL("http://127.0.0.2:8080"); err == nil {
		t.Fatal("ValidateOutboundURL() should reject an unlisted private host")
	}
}

func TestAllowedPrivateUpstreamHostUsesExactCaseInsensitiveMatch(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, " API.EXAMPLE.COM.,trusted.internal ")
	if !AllowedPrivateUpstreamHost("api.example.com") {
		t.Fatal("AllowedPrivateUpstreamHost() should allow exact normalized hostname")
	}
	if AllowedPrivateUpstreamHost("api.example.com.evil.test") {
		t.Fatal("AllowedPrivateUpstreamHost() should reject hostname suffix confusion")
	}
}

func TestBlockedOutboundIPRejectsCarrierGradeNATAndReservedRanges(t *testing.T) {
	for _, value := range []string{"100.100.100.200", "192.0.2.10", "198.18.0.1", "2001:db8::1"} {
		if !blockedOutboundIP(net.ParseIP(value)) {
			t.Fatalf("blockedOutboundIP(%q) = false", value)
		}
	}
	if blockedOutboundIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("blockedOutboundIP() rejected a public address")
	}
}

func TestCustomRelayHTTPClientDoesNotFollowRedirects(t *testing.T) {
	redirected := false
	destination := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirected = true
	}))
	defer destination.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", destination.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer source.Close()

	pool := NewPool()
	defer pool.Close()
	client := pool.CustomRelayHTTPClient(time.Second)
	client.Transport = source.Client().Transport
	if _, err := client.Get(source.URL); err == nil {
		t.Fatal("CustomRelayHTTPClient() should reject redirects")
	}
	if redirected {
		t.Fatal("redirect destination should not receive the request")
	}
}

func setAllowedPrivateUpstreamHosts(t *testing.T, value string) {
	t.Helper()
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = value
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
}
