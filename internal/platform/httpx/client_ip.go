package httpx

import (
	"mfncanvas/internal/platform/config"
	"net"
	"strings"
)

// ClientIP 解析请求来源 IP：只有直连地址属于 TRUSTED_PROXIES 时才采信 X-Forwarded-For，
// 默认配置下完全忽略转发头，防止客户端伪造来源 IP 绕过限流/风控。
func ClientIP(remoteAddr string, forwardedFor string) string {
	remoteIP := parseRemoteIP(remoteAddr)
	if remoteIP == "" {
		return ""
	}
	if !isTrustedProxyIP(remoteIP) {
		return remoteIP
	}
	parts := strings.Split(forwardedFor, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := parseRemoteIP(parts[i])
		if candidate == "" {
			continue
		}
		if !isTrustedProxyIP(candidate) || i == 0 {
			return candidate
		}
	}
	return remoteIP
}

func parseRemoteIP(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	host := value
	if parsedHost, _, err := net.SplitHostPort(value); err == nil {
		host = parsedHost
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func isTrustedProxyIP(ipValue string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipValue))
	if ip == nil {
		return false
	}
	for _, raw := range config.TrustedProxyList() {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			if _, network, err := net.ParseCIDR(item); err == nil && network.Contains(ip) {
				return true
			}
			continue
		}
		if trusted := net.ParseIP(item); trusted != nil && trusted.Equal(ip) {
			return true
		}
	}
	return false
}
