package outbound

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// allowedPrivateMCPHost 仅使用 MCP 独立白名单（MCP_ALLOWED_PRIVATE_HOSTS），与普通上游白名单互不影响。
func allowedPrivateMCPHost(raw string) bool {
	return allowedHostInAllowlist(raw, mcpAllowedPrivateHosts())
}

func resolveMCPHost(ctx context.Context, address string) ([]net.IP, error) {
	host, port := splitOutboundHostPort(address)
	key := host
	if port != "" {
		key = net.JoinHostPort(host, port)
	}
	trusted := allowedPrivateMCPHost(key)
	addresses, err := resolveOutboundHostWithPolicy(ctx, host, trusted)
	if err != nil {
		return nil, err
	}
	if !trusted {
		for _, ip := range addresses {
			if blockedCustomRelayIP(ip) {
				return nil, BadRequest("MCP 不允许访问本机、私网或保留地址")
			}
		}
	}
	return addresses, nil
}

func ValidateMCPURL(ctx context.Context, raw string) (*url.URL, error) {
	if len(raw) > 4096 {
		return nil, BadRequest("MCP 地址过长")
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" || !parsed.IsAbs() || parsed.User != nil || parsed.Fragment != "" {
		return nil, BadRequest("MCP 地址无效或包含认证信息、片段")
	}
	hostPort := outboundURLHostPort(parsed)
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && allowedPrivateMCPHost(hostPort)) {
		return nil, BadRequest("MCP 必须使用 HTTPS；HTTP 仅允许 MCP 独立白名单内的主机")
	}
	if _, err := resolveMCPHost(ctx, hostPort); err != nil {
		return nil, err
	}
	return parsed, nil
}

func newMCPTransport() *http.Transport {
	transport := newOutboundTransport(resolveMCPHost)
	// MCP 始终先本地解析并钉住已验证 IP，且不继承环境代理，避免代理远端解析绕过白名单。
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := resolveMCPHost(ctx, net.JoinHostPort(normalizeOutboundHost(host), port))
		if err != nil {
			return nil, err
		}
		return dialAllIPs(ctx, network, port, addresses, func(ctx context.Context, network string, ip net.IP, port string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		})
	}
	transport.MaxConnsPerHost = 16
	return transport
}

func (p *Pool) MCPHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Transport: p.mcp, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("MCP 请求不允许重定向")
	}}
}
