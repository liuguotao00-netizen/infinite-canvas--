package outbound

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/platform/outbound/outboundtest"
)

func startConnectProxy(t *testing.T) (string, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	targets := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				reader := bufio.NewReader(client)
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				fields := strings.Fields(line)
				if len(fields) < 2 || fields[0] != http.MethodConnect {
					_, _ = io.WriteString(client, "HTTP/1.1 405 Method Not Allowed\r\n\r\n")
					return
				}
				target := fields[1]
				for {
					header, err := reader.ReadString('\n')
					if err != nil || header == "\r\n" || header == "\n" {
						break
					}
				}
				targets <- target
				upstream, err := net.DialTimeout("tcp", target, 2*time.Second)
				if err != nil {
					_, _ = io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer upstream.Close()
				_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(upstream, reader); done <- struct{}{} }()
				go func() { _, _ = io.Copy(client, upstream); done <- struct{}{} }()
				<-done
			}(conn)
		}
	}()
	return "http://" + listener.Addr().String(), targets
}

func startSocks5Proxy(t *testing.T) (string, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	targets := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				header := make([]byte, 2)
				if _, err := io.ReadFull(client, header); err != nil || header[0] != 5 {
					return
				}
				methods := make([]byte, int(header[1]))
				if _, err := io.ReadFull(client, methods); err != nil {
					return
				}
				_, _ = client.Write([]byte{5, 0})
				request := make([]byte, 4)
				if _, err := io.ReadFull(client, request); err != nil || request[1] != 1 {
					return
				}
				var host string
				switch request[3] {
				case 1:
					ip := make([]byte, 4)
					if _, err := io.ReadFull(client, ip); err != nil {
						return
					}
					host = net.IP(ip).String()
				case 3:
					length := make([]byte, 1)
					if _, err := io.ReadFull(client, length); err != nil {
						return
					}
					domain := make([]byte, int(length[0]))
					if _, err := io.ReadFull(client, domain); err != nil {
						return
					}
					host = string(domain)
				default:
					return
				}
				portBytes := make([]byte, 2)
				if _, err := io.ReadFull(client, portBytes); err != nil {
					return
				}
				port := binary.BigEndian.Uint16(portBytes)
				target := net.JoinHostPort(host, fmt.Sprintf("%d", port))
				targets <- target
				upstream, err := net.DialTimeout("tcp", target, 2*time.Second)
				if err != nil {
					_, _ = client.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				defer upstream.Close()
				_, _ = client.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(upstream, client); done <- struct{}{} }()
				go func() { _, _ = io.Copy(client, upstream); done <- struct{}{} }()
				<-done
			}(conn)
		}
	}()
	return listener.Addr().String(), targets
}

func TestHTTPProxyPinsResolvedIPAndPreservesHost(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "proxy.test")
	outboundtest.DNS(t, [4]byte{127, 0, 0, 1}, "proxy.test")
	var hostMu sync.Mutex
	observedHost := ""
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hostMu.Lock()
		observedHost = r.Host
		hostMu.Unlock()
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()
	targetURL := strings.TrimPrefix(target.URL, "http://")
	proxyURL, connectTargets := startConnectProxy(t)
	pool := NewPool()
	t.Cleanup(pool.Close)
	client := pool.OutboundHTTPClientWithProxy(3*time.Second, proxyURL)
	request, err := http.NewRequest(http.MethodGet, "http://proxy.test:"+strings.Split(targetURL, ":")[1]+"/hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("proxy request failed: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if string(body) != "ok" || response.StatusCode != http.StatusOK {
		t.Fatalf("proxy response = %d %q", response.StatusCode, body)
	}
	select {
	case targetSeen := <-connectTargets:
		if !strings.HasPrefix(targetSeen, "127.0.0.1:") {
			t.Fatalf("CONNECT target must pin resolved IP, got %q", targetSeen)
		}
		if strings.Contains(targetSeen, "proxy.test") {
			t.Fatalf("CONNECT target must not contain domain, got %q", targetSeen)
		}
	default:
		t.Fatal("HTTP proxy was not used")
	}
	hostMu.Lock()
	defer hostMu.Unlock()
	if !strings.HasPrefix(observedHost, "proxy.test:") {
		t.Fatalf("upstream Host = %q, want original domain", observedHost)
	}
}

func TestHTTPProxyRejectsUnvalidatedPrivateTargetWithoutContactingProxy(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	outboundtest.DNS(t, [4]byte{127, 0, 0, 1}, "private.test")
	proxyURL, connectTargets := startConnectProxy(t)
	pool := NewPool()
	t.Cleanup(pool.Close)
	client := pool.OutboundHTTPClientWithProxy(2*time.Second, proxyURL)
	request, _ := http.NewRequest(http.MethodGet, "http://private.test/hello", nil)
	if _, err := client.Do(request); err == nil {
		t.Fatal("private target through proxy must be rejected")
	}
	select {
	case target := <-connectTargets:
		t.Fatalf("proxy must not be contacted for rejected target: %s", target)
	default:
	}
}

func TestSOCKS5PinsResolvedIPAndPreservesHost(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "socks.test")
	outboundtest.DNS(t, [4]byte{127, 0, 0, 1}, "socks.test")
	var hostMu sync.Mutex
	observedHost := ""
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hostMu.Lock()
		observedHost = r.Host
		hostMu.Unlock()
		_, _ = io.WriteString(w, "socks-ok")
	}))
	defer target.Close()
	port := strings.Split(strings.TrimPrefix(target.URL, "http://"), ":")[1]
	proxyAddr, socksTargets := startSocks5Proxy(t)
	pool := NewPool()
	t.Cleanup(pool.Close)
	client := pool.OutboundHTTPClientWithProxy(3*time.Second, "socks5://"+proxyAddr)
	request, _ := http.NewRequest(http.MethodGet, "http://socks.test:"+port+"/hello", nil)
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("socks request failed: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if string(body) != "socks-ok" {
		t.Fatalf("socks body = %q", body)
	}
	select {
	case targetSeen := <-socksTargets:
		if !strings.HasPrefix(targetSeen, "127.0.0.1:") {
			t.Fatalf("SOCKS target must pin resolved IP, got %q", targetSeen)
		}
	default:
		t.Fatal("SOCKS proxy was not used")
	}
	hostMu.Lock()
	defer hostMu.Unlock()
	if !strings.HasPrefix(observedHost, "socks.test:") {
		t.Fatalf("upstream Host = %q, want original domain", observedHost)
	}
}

func TestDialAllIPsTriesAllAddressesInOrder(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	var attempts []string
	got, err := dialAllIPs(context.Background(), "tcp", "443", []net.IP{net.ParseIP("127.0.0.9"), net.ParseIP("127.0.0.1")}, func(ctx context.Context, network string, ip net.IP, port string) (net.Conn, error) {
		attempts = append(attempts, net.JoinHostPort(ip.String(), port))
		if len(attempts) == 1 {
			return nil, errors.New("first address unreachable")
		}
		return client, nil
	})
	if err != nil || got == nil || len(attempts) != 2 || attempts[0] != "127.0.0.9:443" || attempts[1] != "127.0.0.1:443" {
		t.Fatalf("dialAllIPs attempts=%v err=%v", attempts, err)
	}
}

func TestTUNFakeIPBlockedUnlessExplicitlyAllowlisted(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	outboundtest.DNS(t, [4]byte{198, 18, 0, 1}, "fake.test")
	if _, err := ValidateOutboundURL("http://fake.test"); err == nil {
		t.Fatal("fake-IP range must be blocked by default")
	}
	setAllowedPrivateUpstreamHosts(t, "fake.test")
	if _, err := ValidateOutboundURL("http://fake.test"); err != nil {
		t.Fatalf("explicit private whitelist should allow fake-IP host: %v", err)
	}
}

func TestDNSRebindingIsRejectedAtDial(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "")
	outboundtest.ScriptedDNS(t, "rebind.test", [4]byte{93, 184, 216, 34}, [4]byte{127, 0, 0, 1})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("rebinding request must never reach private target")
	}))
	defer target.Close()
	pool := NewPool()
	t.Cleanup(pool.Close)
	client := pool.OutboundHTTPClient(2 * time.Second)
	// 首次校验解析出公网地址通过，拨号时 DNS 变为回环地址必须被拦截。
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rebind.test/", nil)
	if _, err := client.Do(request); err == nil {
		t.Fatal("DNS rebinding request must fail closed")
	}
}

func TestAllowedPrivateUpstreamHostIPv6AndPort(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "[::1]:8080")
	if !AllowedPrivateUpstreamHost("[::1]:8080") {
		t.Fatal("IPv6 host:port allowlist failed")
	}
	if AllowedPrivateUpstreamHost("[::1]:9090") {
		t.Fatal("IPv6 port mismatch must be rejected")
	}
	if _, err := ValidateOutboundURL("http://[::1]:9090"); err == nil {
		t.Fatal("unlisted IPv6 port must be rejected")
	}
}

func TestBlockedOutboundIPv6SpecialRanges(t *testing.T) {
	blocked := []string{
		"::1",
		"::",
		"::7f00:1",
		"::10.0.0.1",
		"::ffff:127.0.0.1",
		"::ffff:7f00:1",
		"::ffff:10.0.0.1",
		"::ffff:0:127.0.0.1",
		"64:ff9b::127.0.0.1",
		"64:ff9b::7f00:1",
		"64:ff9b:1::10.0.0.1",
		"2002:7f00:1::1",
		"2001:0:4136:e378:8000:63bf:3fff:fdd2",
		"2001:2::1",
		"2001:db8::1",
		"100::1",
		"fc00::1",
		"fd12:3456::1",
		"fe80::1",
		"fec0::1",
		"ff02::1",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse test IP %q", raw)
		}
		if !blockedOutboundIP(ip) {
			t.Fatalf("outbound SSRF filter must block %q", raw)
		}
	}

	allowed := []string{
		"93.184.216.34",
		"2606:2800:220:1:248:1893:25c8:1946",
		"2001:4860:4860::8888",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse allowed IP %q", raw)
		}
		if blockedOutboundIP(ip) {
			t.Fatalf("public IP %q must not be blocked", raw)
		}
	}
}

// startSilentConnectProxy 启动一个只 Accept TCP 连接但永不回包的本地假代理，用于验证 CONNECT 握手超时与取消机制。
func startSilentConnectProxy(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu    sync.Mutex
		conns []net.Conn
	)
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()
	return "http://" + listener.Addr().String()
}

func TestHTTPProxyCONNECTAbortsOnContextTimeoutAndCancel(t *testing.T) {
	setAllowedPrivateUpstreamHosts(t, "silent.test")
	outboundtest.DNS(t, [4]byte{127, 0, 0, 1}, "silent.test")
	proxyURL := startSilentConnectProxy(t)
	pool := NewPool()
	t.Cleanup(pool.Close)
	client := pool.OutboundHTTPClientWithProxy(10*time.Second, proxyURL)

	t.Run("context deadline interrupts hanging CONNECT", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://silent.test:8080/ping", nil)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		resp, err := client.Do(req)
		elapsed := time.Since(start)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			t.Fatal("expected error from silent proxy CONNECT")
		}
		if elapsed > 2*time.Second {
			t.Fatalf("CONNECT hung for %v, expected abort near 150ms deadline", elapsed)
		}
	})

	t.Run("context cancel interrupts hanging CONNECT", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel()
		}()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://silent.test:8080/ping", nil)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		resp, err := client.Do(req)
		elapsed := time.Since(start)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			t.Fatal("expected error when ctx is cancelled during CONNECT")
		}
		if elapsed > 2*time.Second {
			t.Fatalf("CONNECT hung for %v after cancel, expected fast abort", elapsed)
		}
	})
}
