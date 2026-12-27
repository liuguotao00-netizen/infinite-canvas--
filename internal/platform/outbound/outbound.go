package outbound

import (
	"container/list"
	"context"
	"errors"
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
	maxProxyURLBytes         = 512
	maxProxyTransports       = 64
	DefaultOutboundUserAgent = "CanvasViewport/1.0 (+https://github.com/ddcat-ai/open-ai-canvas)"
)

type OutboundHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type proxyTransportEntry struct {
	url       string
	transport *http.Transport
}

// Pool 按安全策略隔离连接，避免不同出口复用已建立的连接。
// proxies 采用有界 LRU（默认上限 64），淘汰时关闭空闲连接防止动态代理配置导致连接池泄漏。
type Pool struct {
	normal     *http.Transport
	mu         sync.Mutex
	proxies    map[string]*list.Element
	proxyOrder *list.List
	maxProxies int
	relay      *http.Transport
	mcp        *http.Transport
}

func NewPool() *Pool {
	return &Pool{
		normal:     newOutboundTransport(resolveOutboundHost),
		proxies:    make(map[string]*list.Element),
		proxyOrder: list.New(),
		maxProxies: maxProxyTransports,
		relay:      newOutboundTransport(resolveCustomRelayHost),
		mcp:        newMCPTransport(),
	}
}

func (p *Pool) Close() {
	p.normal.CloseIdleConnections()
	p.mu.Lock()
	transports := make([]*http.Transport, 0, len(p.proxies))
	for _, elem := range p.proxies {
		if entry, ok := elem.Value.(*proxyTransportEntry); ok && entry.transport != nil {
			transports = append(transports, entry.transport)
		}
	}
	clear(p.proxies)
	if p.proxyOrder != nil {
		p.proxyOrder.Init()
	}
	p.mu.Unlock()
	for _, transport := range transports {
		transport.CloseIdleConnections()
	}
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

// archtest:immutable 只读共享回环连接池，供 LoopbackHTTPClient 复用，避免每请求新建 Transport 泄漏连接与后台协程。
var sharedLoopbackTransport = newLoopbackTransport()

func newLoopbackTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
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
}

func checkLoopbackRedirect(req *http.Request, via []*http.Request) error {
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

// LoopbackHTTPClient 创建只允许访问本机回环地址的客户端（无代理、逐跳校验），
// 底层复用受控共享回环 Transport，避免每次调用创建独立连接池造成泄漏。
func LoopbackHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport:     sharedLoopbackTransport,
		Timeout:       timeout,
		CheckRedirect: checkLoopbackRedirect,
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

// proxyTransport 按代理 URL 通过有界 LRU 缓存独立连接池（代理地址可能包含认证信息，不跨代理复用连接）。
// 超过容量上限时淘汰最久未使用的代理连接池并主动释放其空闲连接。
func (p *Pool) proxyTransport(proxyURL string) (*http.Transport, error) {
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return p.normal, nil
	}
	var evicted []*http.Transport
	p.mu.Lock()
	if p.proxies == nil {
		p.proxies = make(map[string]*list.Element)
	}
	if p.proxyOrder == nil {
		p.proxyOrder = list.New()
	}
	if elem, ok := p.proxies[proxyURL]; ok {
		p.proxyOrder.MoveToFront(elem)
		transport := elem.Value.(*proxyTransportEntry).transport
		p.mu.Unlock()
		return transport, nil
	}
	transport := newOutboundTransportWithProxy(proxyURL)
	if transport != nil {
		elem := p.proxyOrder.PushFront(&proxyTransportEntry{url: proxyURL, transport: transport})
		p.proxies[proxyURL] = elem
		limit := p.maxProxies
		if limit <= 0 {
			limit = maxProxyTransports
		}
		for p.proxyOrder.Len() > limit {
			back := p.proxyOrder.Back()
			if back == nil {
				break
			}
			p.proxyOrder.Remove(back)
			entry := back.Value.(*proxyTransportEntry)
			delete(p.proxies, entry.url)
			if entry.transport != nil {
				evicted = append(evicted, entry.transport)
			}
		}
	}
	p.mu.Unlock()
	for _, old := range evicted {
		old.CloseIdleConnections()
	}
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

func ApplyOutboundHeaders(req *http.Request, headers []OutboundHeader) {
	if req == nil {
		return
	}
	for _, item := range headers {
		req.Header.Set(item.Name, item.Value)
	}
}
