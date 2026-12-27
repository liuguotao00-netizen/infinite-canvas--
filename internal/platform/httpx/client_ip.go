package httpx

import (
	"mfncanvas/internal/platform/config"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIPFromRequest 统一按 config.TrustedProxyList()（与 Gin SetTrustedProxies 相同策略）解析真实客户端 IP：
// 1. 当直连 peer 不在 TRUSTED_PROXIES 时直接返回直连地址，完全忽略 X-Forwarded-For / X-Real-IP；
// 2. 合并全部同名 X-Forwarded-For 头（防多头欺骗）并从右向左回溯可信代理链，遇到非法项立即 fail-closed 停止回溯；
// 3. 当 X-Forwarded-For 缺失时再回退校验 X-Real-IP；
// 4. 统一做 IPv4-mapped IPv6 Unmap 归一化，消除 Gin c.ClientIP() 与 httpx.ClientIP 的双套策略分歧。
func ClientIPFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	return resolveClientIP(r.RemoteAddr, r.Header.Values("X-Forwarded-For"), r.Header.Get("X-Real-IP"))
}

// ClientIP 解析请求来源 IP：只有直连地址属于 TRUSTED_PROXIES 时才采信 X-Forwarded-For，
// 默认配置下完全忽略转发头，防止客户端伪造来源 IP 绕过限流/风控。
func ClientIP(remoteAddr string, forwardedFor string) string {
	var forwarded []string
	if strings.TrimSpace(forwardedFor) != "" {
		forwarded = []string{forwardedFor}
	}
	return resolveClientIP(remoteAddr, forwarded, "")
}

// IsTrustedProxyRemoteAddr 判断 HTTP 请求直连地址（host 或 host:port）是否位于 TRUSTED_PROXIES 白名单内。
func IsTrustedProxyRemoteAddr(remoteAddr string) bool {
	addr, ok := parseIPAddr(remoteAddr)
	if !ok {
		return false
	}
	return isTrustedProxyAddr(addr)
}

func resolveClientIP(remoteAddr string, forwardedHeaders []string, realIPHeader string) string {
	remoteIP, ok := parseIPAddr(remoteAddr)
	if !ok {
		return ""
	}
	if !isTrustedProxyAddr(remoteIP) {
		return remoteIP.String()
	}

	// 按 RFC 9110 顺序展平全部 X-Forwarded-For 头（最右为最近一跳可信代理追加）。
	var hops []string
	for _, header := range forwardedHeaders {
		if strings.TrimSpace(header) == "" {
			continue
		}
		for _, part := range strings.Split(header, ",") {
			hops = append(hops, part)
		}
	}
	if len(hops) > 0 {
		lastTrusted := remoteIP
		for i := len(hops) - 1; i >= 0; i-- {
			candidate, valid := parseIPAddr(hops[i])
			if !valid {
				// 遇到非法条目立即停止向左追溯，防止跳过垃圾段采信客户端伪造的左侧 IP。
				return lastTrusted.String()
			}
			if !isTrustedProxyAddr(candidate) || i == 0 {
				return candidate.String()
			}
			lastTrusted = candidate
		}
		return lastTrusted.String()
	}

	if realIP, valid := parseIPAddr(realIPHeader); valid {
		return realIP.String()
	}
	return remoteIP.String()
}

func parseIPAddr(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return netip.Addr{}, false
	}
	host := value
	if parsedHost, _, err := net.SplitHostPort(value); err == nil {
		host = parsedHost
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isTrustedProxyAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	for _, raw := range config.TrustedProxyList() {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			if prefix, err := netip.ParsePrefix(item); err == nil && prefix.Contains(addr) {
				return true
			}
			continue
		}
		if trusted, err := netip.ParseAddr(item); err == nil && trusted.Unmap() == addr {
			return true
		}
	}
	return false
}
