package outbound

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"

	"golang.org/x/net/http/httpproxy"
	"golang.org/x/net/proxy"
)

func newOutboundTransport(resolveHost func(context.Context, string) ([]net.IP, error)) *http.Transport {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network string, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := resolveHost(ctx, net.JoinHostPort(normalizeOutboundHost(host), port))
			if err != nil {
				return nil, err
			}
			return dialAllIPs(ctx, network, port, addresses, func(ctx context.Context, network string, ip net.IP, port string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			})
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func outboundProxyFromEnvironment(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	return httpproxy.FromEnvironment().ProxyFunc()(req.URL)
}

// dialAllIPs 依次尝试全部已通过策略校验的 IP，任一失败切换到下一个；全部失败返回聚合错误。
func dialAllIPs(ctx context.Context, network, port string, addresses []net.IP, dialOne func(context.Context, string, net.IP, string) (net.Conn, error)) (net.Conn, error) {
	if len(addresses) == 0 {
		return nil, errors.New("外部服务域名没有可用地址")
	}
	var errs []error
	for _, ip := range addresses {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := dialOne(ctx, network, ip, port)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// newOutboundTransportWithProxy 创建使用指定代理的 Transport。
// 支持 socks5://、socks5h://、http://、https://；返回 nil 表示代理 URL 无效。
// DNS 策略统一 fail-closed：先本地解析目标并校验所有地址，再使用已验证 IP 建立连接；
// SOCKS 直接把已验证 IP 交给代理；HTTP(S) 代理通过 CONNECT ip:port 钉住 IP，同时保留原始 Host/SNI。
// TUN/VPN fake-IP 模式不被隐式支持（fake-IP 属于保留网段会被拦截），需显式通过白名单放行对应主机。
func newOutboundTransportWithProxy(proxyURL string) *http.Transport {
	parsed, err := ValidateProxyURL(proxyURL)
	if err != nil || parsed == nil {
		return nil
	}
	scheme := strings.ToLower(parsed.Scheme)
	forwardDialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}

	transport := &http.Transport{
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
	}

	switch scheme {
	case "socks5", "socks5h":
		d, derr := proxy.FromURL(parsed, forwardDialer)
		if derr != nil {
			return nil
		}
		contextDialer, ok := d.(proxy.ContextDialer)
		if !ok {
			return nil
		}
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			normalizedHost := normalizeOutboundHost(host)
			addresses, err := resolveOutboundHostWithPolicy(ctx, normalizedHost, AllowedPrivateUpstreamHost(net.JoinHostPort(normalizedHost, port)))
			if err != nil {
				return nil, err
			}
			return dialAllIPs(ctx, network, port, addresses, func(ctx context.Context, network string, ip net.IP, port string) (net.Conn, error) {
				return contextDialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			})
		}
	case "http", "https":
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			normalizedHost := normalizeOutboundHost(host)
			addresses, err := resolveOutboundHostWithPolicy(ctx, normalizedHost, AllowedPrivateUpstreamHost(net.JoinHostPort(normalizedHost, port)))
			if err != nil {
				return nil, err
			}
			return dialAllIPs(ctx, network, port, addresses, func(ctx context.Context, network string, ip net.IP, port string) (net.Conn, error) {
				return dialHTTPProxyCONNECT(ctx, parsed, ip, port, normalizedHost)
			})
		}
	default:
		return nil
	}

	return transport
}

const httpProxyConnectTimeout = 15 * time.Second

// dialHTTPProxyCONNECT 通过 HTTP(S) 代理 CONNECT 到已验证的目标 IP:port，避免代理远端解析域名造成 DNS rebinding。
// 握手阶段同时绑定 ctx 取消与 15s 默认超时，避免无响应代理挂死 goroutine；握手成功后清除 deadline 并注销取消监听。
func dialHTTPProxyCONNECT(ctx context.Context, proxyURL *url.URL, ip net.IP, targetPort, targetHost string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: httpProxyConnectTimeout, KeepAlive: 30 * time.Second}
	proxyPort := proxyURL.Port()
	if proxyPort == "" {
		if strings.EqualFold(proxyURL.Scheme, "https") {
			proxyPort = "443"
		} else {
			proxyPort = "80"
		}
	}
	proxyAddress := net.JoinHostPort(proxyURL.Hostname(), proxyPort)
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddress)
	if err != nil {
		return nil, fmt.Errorf("连接 HTTP 代理失败: %w", err)
	}
	rawConn := conn
	stop := context.AfterFunc(ctx, func() {
		_ = rawConn.Close()
	})
	defer stop()

	deadline := time.Now().Add(httpProxyConnectTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("设置代理连接超时失败: %w", err)
	}

	if strings.EqualFold(proxyURL.Scheme, "https") {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: proxyURL.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("代理 TLS 握手失败: %w", err)
		}
		conn = tlsConn
	}
	targetAddress := net.JoinHostPort(ip.String(), targetPort)
	hostHeader := net.JoinHostPort(targetHost, targetPort)
	connect := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n", targetAddress, hostHeader)
	if proxyURL.User != nil {
		password, _ := proxyURL.User.Password()
		token := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + password))
		connect += "Proxy-Authorization: Basic " + token + "\r\n"
	}
	connect += "\r\n"
	if _, err := conn.Write([]byte(connect)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("写入代理 CONNECT 失败: %w", err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("读取代理 CONNECT 响应失败: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("代理 CONNECT 返回失败状态 %d", response.StatusCode)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("清除代理连接超时失败: %w", err)
	}
	if !stop() {
		_ = conn.Close()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, context.Canceled
	}
	return &bufferedConn{Conn: conn, reader: reader}, nil
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(buffer []byte) (int, error) {
	return c.reader.Read(buffer)
}

func ValidateOutboundHost(host string) error {
	ctx, cancel := kernel.BoundedContext(5 * time.Second)
	defer cancel()
	_, err := resolveOutboundHost(ctx, host)
	return err
}

func resolveOutboundHost(ctx context.Context, address string) ([]net.IP, error) {
	host, port := splitOutboundHostPort(address)
	key := host
	if port != "" {
		key = net.JoinHostPort(host, port)
	}
	return resolveOutboundHostWithPolicy(ctx, host, AllowedPrivateUpstreamHost(key))
}

func resolveCustomRelayHost(ctx context.Context, address string) ([]net.IP, error) {
	host, port := splitOutboundHostPort(address)
	key := host
	if port != "" {
		key = net.JoinHostPort(host, port)
	}
	allowPrivateHost := AllowedPrivateUpstreamHost(key)
	addresses, err := resolveOutboundHostWithPolicy(ctx, host, allowPrivateHost)
	if err != nil {
		return nil, err
	}
	if !allowPrivateHost {
		for _, ip := range addresses {
			if blockedOutboundIP(ip) {
				return nil, BadRequest("不允许访问保留地址或特殊用途地址")
			}
		}
	}
	return addresses, nil
}

func resolveOutboundHostWithPolicy(ctx context.Context, host string, allowPrivateHost bool) ([]net.IP, error) {
	host = normalizeOutboundHost(host)
	if host == "" {
		return nil, BadRequest("外部服务域名无效")
	}
	if !allowPrivateHost && (host == "localhost" || strings.HasSuffix(host, ".localhost")) {
		return nil, BadRequest("不允许访问本机或内网地址")
	}
	addresses, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		failure := kernel.WrapAppError(http.StatusBadGateway, "外部服务域名解析失败，请检查渠道域名和后端 DNS 配置", err)
		failure.Reason = kernel.ReasonUpstreamDNSFailed
		return nil, failure
	}
	if len(addresses) == 0 {
		failure := kernel.NewAppError(http.StatusBadGateway, "外部服务域名没有可用地址，请检查渠道域名和后端 DNS 配置")
		failure.Reason = kernel.ReasonUpstreamDNSFailed
		return nil, failure
	}
	if !allowPrivateHost {
		for _, ip := range addresses {
			if blockedOutboundIP(ip) {
				return nil, BadRequest("不允许访问本机、内网或链路本地地址")
			}
		}
	}
	return addresses, nil
}

func blockedOutboundIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalMulticast() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	address = address.Unmap()
	for _, prefix := range blockedOutboundPrefixes() {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

func blockedOutboundPrefixes() []netip.Prefix {
	prefixes := []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("255.255.255.255/32"),
		// IPv6 特殊保留与过渡隧道段：防止 NAT64、IPv4-compatible、IPv4-translated、6to4、Teredo 绕过 SSRF 拦截。
		netip.MustParsePrefix("::/96"),
		netip.MustParsePrefix("::ffff:0:0:0/96"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("100::/64"),
		netip.MustParsePrefix("2001::/32"),
		netip.MustParsePrefix("2001:2::/48"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("fec0::/10"),
	}
	return prefixes
}

func splitOutboundHostPort(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if host, port, err := net.SplitHostPort(raw); err == nil {
		return normalizeOutboundHost(host), strings.TrimSpace(port)
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		return normalizeOutboundHost(strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")), ""
	}
	return normalizeOutboundHost(raw), ""
}

func outboundURLHostPort(parsed *url.URL) string {
	if parsed == nil {
		return ""
	}
	host := normalizeOutboundHost(parsed.Hostname())
	if host == "" {
		return ""
	}
	port := parsed.Port()
	if port == "" {
		if strings.EqualFold(parsed.Scheme, "http") {
			port = "80"
		} else {
			port = "443"
		}
	}
	return net.JoinHostPort(host, port)
}

// URLHostPort 返回规范化 host:port（补齐 http/https 默认端口，IPv6 带方括号），供白名单精确匹配复用。
func URLHostPort(parsed *url.URL) string {
	return outboundURLHostPort(parsed)
}

func allowedHostInAllowlist(raw, configured string) bool {
	host, port := splitOutboundHostPort(raw)
	if host == "" {
		return false
	}
	for _, item := range strings.Split(configured, ",") {
		allowedHost, allowedPort := splitOutboundHostPort(item)
		if allowedHost == "" || allowedHost != host {
			continue
		}
		if allowedPort != "" && allowedPort != port {
			continue
		}
		return true
	}
	return false
}

// AllowedPrivateUpstreamHost 只认 CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS 中的精确主机白名单；配置项支持 host 或 host:port。
// 配置 host 时允许该主机任意端口；配置 host:port 时必须精确匹配 Scheme 默认端口或显式端口。
func AllowedPrivateUpstreamHost(raw string) bool {
	return allowedHostInAllowlist(raw, config.Cfg.AllowedPrivateUpstreamHosts)
}

func mcpAllowedPrivateHosts() string {
	return config.Cfg.AllowedPrivateMCPHosts
}

func normalizeOutboundHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func IsPublicMediaURL(raw string, allowHTTP bool) bool {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed.User != nil || (parsed.Scheme != "https" && !(allowHTTP && parsed.Scheme == "http")) {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		return !blockedOutboundIP(ip)
	}
	return strings.Contains(host, ".") && !strings.ContainsAny(host, ":%") && !strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".local")
}
