package outbound

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxOutboundRedirects     = 5
	maxOutboundHeaderCount   = 32
	maxOutboundHeaderBytes   = 16 << 10
	maxProxyURLBytes         = 512
	CustomRelayHeadersHeader = "X-Canvas-Upstream-Headers"
	DefaultOutboundUserAgent = "CanvasViewport/1.0 (+https://github.com/ddcat-ai/open-ai-canvas)"
)

type OutboundHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Pool 按安全策略隔离连接，避免不同出口复用已建立的连接。
type Pool struct {
	normal  *http.Transport
	mu      sync.Mutex
	proxies map[string]*http.Transport
	relay   *http.Transport
	mcp     *http.Transport
}

func NewPool() *Pool {
	return &Pool{normal: newOutboundTransport(resolveOutboundHost), proxies: make(map[string]*http.Transport), relay: newOutboundTransport(resolveCustomRelayHost), mcp: newMCPTransport()}
}

func (p *Pool) Close() {
	p.normal.CloseIdleConnections()
	p.mu.Lock()
	for _, transport := range p.proxies {
		transport.CloseIdleConnections()
	}
	clear(p.proxies)
	p.mu.Unlock()
	p.relay.CloseIdleConnections()
	p.mcp.CloseIdleConnections()
}

func ValidateOutboundURL(rawURL string) (*url.URL, error) {
	parsed, err := parseOutboundURL(rawURL)
	if err != nil {
		return nil, err
	}
	if err := ValidateOutboundHost(outboundURLHostPort(parsed)); err != nil {
		return nil, err
	}
	return parsed, nil
}

// ValidateOutboundURLWithProxy 对代理场景执行与直连一致的 SSRF 防护：
// 代理只改变出口路径，绝不绕过目标域名解析后的私网/回环/保留地址拦截。
// 重定向的每一跳都会再次经过本函数校验。
func ValidateOutboundURLWithProxy(rawURL string, proxyURL string) (*url.URL, error) {
	if strings.TrimSpace(proxyURL) == "" {
		return ValidateOutboundURL(rawURL)
	}
	if _, err := ValidateProxyURL(proxyURL); err != nil {
		return nil, err
	}
	parsed, err := parseOutboundURL(rawURL)
	if err != nil {
		return nil, err
	}
	host := normalizeOutboundHost(parsed.Hostname())
	allowPrivateHost := AllowedPrivateUpstreamHost(outboundURLHostPort(parsed))
	if !allowPrivateHost && (host == "localhost" || strings.HasSuffix(host, ".localhost")) {
		return nil, BadRequest("不允许访问本机或内网地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !allowPrivateHost && blockedOutboundIP(ip) {
			return nil, BadRequest("不允许访问本机、内网或链路本地地址")
		}
		return parsed, nil
	}
	// 域名必须在本地解析并校验所有解析结果，防止代理远端解析绕过私网防护。
	ctx, cancel := kernel.BoundedContext(5 * time.Second)
	defer cancel()
	if _, err := resolveOutboundHostWithPolicy(ctx, host, allowPrivateHost); err != nil {
		return nil, err
	}
	return parsed, nil
}

func parseOutboundURL(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" {
		return nil, BadRequest("外部服务地址无效")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, BadRequest("外部服务地址只支持 http/https")
	}
	if parsed.User != nil {
		return nil, BadRequest("外部服务地址不允许包含认证信息")
	}
	return parsed, nil
}

// 用户自定义渠道必须使用更严格的出口策略：不接受 URL 凭据，且仅部署者精确配置的
// 主机可以路由到私网或使用会明文传输 API Key 的 HTTP。
func ValidateCustomRelayURL(rawURL string) (*url.URL, error) {
	if len(strings.TrimSpace(rawURL)) > 4096 {
		return nil, BadRequest("自定义渠道地址过长")
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Hostname() == "" || !parsed.IsAbs() {
		return nil, BadRequest("自定义渠道地址无效")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "http" {
		return nil, BadRequest("自定义渠道地址只支持 http/https")
	}
	if scheme == "http" && !AllowedPrivateUpstreamHost(outboundURLHostPort(parsed)) {
		return nil, BadRequest("自定义渠道 HTTP 仅允许访问已配置的可信上游主机")
	}
	if parsed.User != nil {
		return nil, BadRequest("自定义渠道地址不允许包含认证信息")
	}
	if parsed.Fragment != "" {
		return nil, BadRequest("自定义渠道地址不允许包含片段")
	}
	if err := validateCustomRelayHost(outboundURLHostPort(parsed)); err != nil {
		return nil, err
	}
	return parsed, nil
}

// ValidateProxyURL 校验渠道级代理地址。代理可以使用认证信息和私网地址，
// 因为它是管理员配置的出口，而不是用户可控的上游 URL。
func ValidateProxyURL(rawURL string) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, nil
	}
	if len(rawURL) > maxProxyURLBytes {
		return nil, BadRequest("渠道代理地址过长")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || !parsed.IsAbs() || parsed.Hostname() == "" {
		return nil, BadRequest("渠道代理地址无效")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "socks5" && scheme != "socks5h" && scheme != "http" && scheme != "https" {
		return nil, BadRequest("渠道代理只支持 socks5/socks5h/http/https")
	}
	if parsed.Fragment != "" {
		return nil, BadRequest("渠道代理地址不允许包含片段")
	}
	return parsed, nil
}

func (p *Pool) OutboundHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: validatingOutboundTransport{next: p.normal, pool: p},
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxOutboundRedirects {
				return errors.New("外部服务重定向次数过多")
			}
			_, err := ValidateOutboundURL(req.URL.String())
			return err
		},
	}
}

// validatingOutboundTransport 在首跳请求发出前执行目标 SSRF 校验；即使部署环境配置了
// HTTP(S)_PROXY，也会切换到钉住已验证 IP 的代理 Transport，绝不跳过私网拦截或让代理远端解析。
type validatingOutboundTransport struct {
	next http.RoundTripper
	pool *Pool
}

func (t validatingOutboundTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, BadRequest("外部服务地址无效")
	}
	if _, err := ValidateOutboundURL(req.URL.String()); err != nil {
		return nil, err
	}
	if t.pool != nil {
		proxyURL, err := outboundProxyFromEnvironment(req)
		if err != nil {
			return nil, err
		}
		if proxyURL != nil {
			transport, err := t.pool.proxyTransport(proxyURL.String())
			if err != nil {
				return nil, err
			}
			return transport.RoundTrip(req)
		}
	}
	return t.next.RoundTrip(req)
}

// LoopbackHTTPClient 创建只允许访问本机回环地址的客户端（无代理、逐跳校验）。
// 由本机插件（如 Eagle）等明确只应访问 127.0.0.1/::1 的调用方使用，避免误用通用出站客户端或裸 http.Client。
func LoopbackHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          20,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			host = normalizeOutboundHost(host)
			if host == "localhost" {
				host = "127.0.0.1"
			}
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() {
				return nil, BadRequest("只允许访问本机回环地址")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		},
	}
	checkLoopback := func(req *http.Request, via []*http.Request) error {
		if len(via) > maxOutboundRedirects {
			return errors.New("外部服务重定向次数过多")
		}
		parsed, err := parseOutboundURL(req.URL.String())
		if err != nil {
			return err
		}
		host := normalizeOutboundHost(parsed.Hostname())
		if host == "localhost" {
			return nil
		}
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return BadRequest("只允许访问本机回环地址")
		}
		return nil
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: checkLoopback,
	}
}

// ProxyURLFor 返回当前环境对该目标地址生效的出站代理地址（无代理返回空串）。
func ProxyURLFor(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	proxyURL, err := outboundProxyFromEnvironment(&http.Request{URL: parsed})
	if err != nil || proxyURL == nil {
		return ""
	}
	return proxyURL.String()
}

// OutboundHTTPClientWithProxy 创建使用指定代理的出站客户端。
// proxyURL 支持 socks5://、http://、https:// 格式；空字符串时回退到同一实例的普通客户端。
func (p *Pool) OutboundHTTPClientWithProxy(timeout time.Duration, proxyURL string) *http.Client {
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return p.OutboundHTTPClient(timeout)
	}
	transport, err := p.proxyTransport(proxyURL)
	if err != nil {
		return &http.Client{Transport: rejectingTransport{err: err}, Timeout: timeout}
	}
	return &http.Client{
		Transport: validatingProxyTransport{next: transport, proxyURL: proxyURL},
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxOutboundRedirects {
				return errors.New("外部服务重定向次数过多")
			}
			_, err := ValidateOutboundURLWithProxy(req.URL.String(), proxyURL)
			return err
		},
	}
}

// proxyTransport 按代理 URL 缓存独立连接池（代理地址可能包含认证信息，不跨代理复用连接）。
func (p *Pool) proxyTransport(proxyURL string) (*http.Transport, error) {
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return p.normal, nil
	}
	p.mu.Lock()
	transport := p.proxies[proxyURL]
	if transport == nil {
		transport = newOutboundTransportWithProxy(proxyURL)
		if transport != nil {
			p.proxies[proxyURL] = transport
		}
	}
	p.mu.Unlock()
	if transport == nil {
		return nil, errors.New("渠道代理地址无效")
	}
	return transport, nil
}

// validatingProxyTransport 在首跳请求与重定向每一跳前强制执行目标 SSRF 校验。
type validatingProxyTransport struct {
	next     http.RoundTripper
	proxyURL string
}

func (t validatingProxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, BadRequest("外部服务地址无效")
	}
	if _, err := ValidateOutboundURLWithProxy(req.URL.String(), t.proxyURL); err != nil {
		return nil, err
	}
	return t.next.RoundTrip(req)
}

type rejectingTransport struct{ err error }

func (t rejectingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, t.err
}

func (p *Pool) CustomRelayHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: p.relay,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("自定义渠道中转不允许重定向")
		},
	}
}

// ApplyDefaultOutboundHeaders 为所有服务端出网请求提供可识别的产品标识，
// 避免 Go 默认 User-Agent 被部分 WAF 或中转网关拦截。
func ApplyDefaultOutboundHeaders(req *http.Request) {
	if req != nil && strings.TrimSpace(req.Header.Get("User-Agent")) == "" {
		req.Header.Set("User-Agent", DefaultOutboundUserAgent)
	}
}

// NormalizeOutboundHeaders 是自定义 Header 的安全边界：允许业务/WAF 校验头和 User-Agent，
// 但禁止覆盖鉴权、请求体协议、代理内部头及 hop-by-hop 头。
func NormalizeOutboundHeaders(headers []OutboundHeader) ([]OutboundHeader, error) {
	if len(headers) > maxOutboundHeaderCount {
		return nil, BadRequest(fmt.Sprintf("自定义请求头最多支持 %d 项", maxOutboundHeaderCount))
	}
	seen := make(map[string]struct{}, len(headers))
	normalized := make([]OutboundHeader, 0, len(headers))
	totalBytes := 0
	for _, item := range headers {
		name := strings.TrimSpace(item.Name)
		value := strings.TrimSpace(item.Value)
		if name == "" && value == "" {
			continue
		}
		if name == "" || !validOutboundHeaderName(name) {
			return nil, BadRequest("自定义请求头名称无效，请使用标准 HTTP Header 名称")
		}
		name = http.CanonicalHeaderKey(name)
		lowerName := strings.ToLower(name)
		if blockedOutboundHeader(lowerName) {
			return nil, BadRequest("请求头 " + name + " 由系统管理，不允许自定义")
		}
		if _, exists := seen[lowerName]; exists {
			return nil, BadRequest("自定义请求头不能重复：" + name)
		}
		if !validOutboundHeaderValue(value) {
			return nil, BadRequest("请求头 " + name + " 的值包含非法控制字符")
		}
		if len(name) > 128 || len(value) > 4096 {
			return nil, BadRequest("单个自定义请求头名称或值过长")
		}
		totalBytes += len(name) + len(value)
		if totalBytes > maxOutboundHeaderBytes {
			return nil, BadRequest("自定义请求头总大小不能超过 16KB")
		}
		seen[lowerName] = struct{}{}
		normalized = append(normalized, OutboundHeader{Name: name, Value: value})
	}
	return normalized, nil
}

func ApplyOutboundHeaders(req *http.Request, headers []OutboundHeader) {
	if req == nil {
		return
	}
	for _, item := range headers {
		req.Header.Set(item.Name, item.Value)
	}
}

func ParseOutboundHeadersJSON(raw string) ([]OutboundHeader, error) {
	if strings.TrimSpace(raw) == "" {
		return []OutboundHeader{}, nil
	}
	var headers []OutboundHeader
	if err := json.Unmarshal([]byte(raw), &headers); err != nil {
		return nil, errors.New("渠道自定义请求头配置损坏")
	}
	return NormalizeOutboundHeaders(headers)
}

func DecodeRelayOutboundHeaders(encoded string) ([]OutboundHeader, error) {
	if strings.TrimSpace(encoded) == "" {
		return []OutboundHeader{}, nil
	}
	if len(encoded) > (maxOutboundHeaderBytes*2)+1024 {
		return nil, BadRequest("自定义请求头配置过大")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, BadRequest("自定义请求头编码无效")
	}
	var headers []OutboundHeader
	if err := json.Unmarshal(data, &headers); err != nil {
		return nil, BadRequest("自定义请求头格式无效")
	}
	return NormalizeOutboundHeaders(headers)
}

func validOutboundHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for index := 0; index < len(name); index++ {
		char := name[index]
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(char)) {
			continue
		}
		return false
	}
	return true
}

func validOutboundHeaderValue(value string) bool {
	for index := 0; index < len(value); index++ {
		char := value[index]
		if char == '\t' || char >= 32 && char != 127 {
			continue
		}
		return false
	}
	return true
}

func blockedOutboundHeader(name string) bool {
	switch name {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "host", "content-length", "content-type", "accept", "connection", "proxy-connection", "keep-alive", "transfer-encoding", "te", "trailer", "upgrade", "forwarded", "x-goog-api-key":
		return true
	}
	return strings.HasPrefix(name, "x-canvas-") || strings.HasPrefix(name, "x-forwarded-")
}
