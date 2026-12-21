package application

import (
	outbound "mfncanvas/internal/platform/outbound"
	"net/http"
	"time"
)

// SafeProxyHTTPClient 统一委托给 platform/outbound，保留 5 次重定向上限和 SSRF 防护。
func (svc MediaClient) SafeProxyHTTPClient() *http.Client {
	return svc.Pool.OutboundHTTPClient(5 * time.Minute)
}

// MediaClient 复用启动时创建的出站连接池，统一执行重定向与地址校验。
type MediaClient struct{ Pool *outbound.Pool }
