package service

import (
	"context"
	"encoding/base64"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

type providerRequestKindKey struct{}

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

func DataURL(mimeType string, data []byte) string {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + strings.Split(mimeType, ";")[0] + ";base64," + base64.StdEncoding.EncodeToString(data)
}
