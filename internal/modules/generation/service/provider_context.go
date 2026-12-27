package service

import (
	"context"
	"encoding/base64"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

type providerRequestKindKey struct{}

type providerLogSourceKey struct{}

func WithProviderRequestKind(ctx context.Context, requestKind string) context.Context {
	return context.WithValue(kernel.EnsureContext(ctx), providerRequestKindKey{}, strings.TrimSpace(requestKind))
}

func ProviderRequestKindFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	kind, _ := ctx.Value(providerRequestKindKey{}).(string)
	return strings.TrimSpace(kind)
}

// WithProviderLogSource 覆盖本次出站请求写入 api_call_logs 的 source 标识（如直连 Agent 步使用 "agent"）。
func WithProviderLogSource(ctx context.Context, source string) context.Context {
	return context.WithValue(kernel.EnsureContext(ctx), providerLogSourceKey{}, strings.TrimSpace(source))
}

// ProviderLogSourceFromContext 读取上下文中的出站日志来源；未设置返回空由调用方回落默认值。
func ProviderLogSourceFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	source, _ := ctx.Value(providerLogSourceKey{}).(string)
	return strings.TrimSpace(source)
}

func DataURL(mimeType string, data []byte) string {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + strings.Split(mimeType, ";")[0] + ";base64," + base64.StdEncoding.EncodeToString(data)
}
