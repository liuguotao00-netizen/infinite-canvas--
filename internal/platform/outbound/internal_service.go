package outbound

import (
	"errors"
	"net"
	"net/http"
	"time"
)

// NewInternalServiceClient 返回用于调用集群内受信任服务（如独立 agent-runner）的 HTTP 客户端。
// 该客户端专用于内部编排端点（非用户可控外部 URL），不设置响应总超时以支持长流式 NDJSON，
// 请求生命周期与超时由调用方传入的 context.Context 控制。
// 为防止携带内部鉴权令牌的请求经环境变量代理外泄或经 3xx 跳转至非预期主机，强制禁用代理与自动重定向。
func NewInternalServiceClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("内部服务请求不允许重定向")
		},
	}
}
