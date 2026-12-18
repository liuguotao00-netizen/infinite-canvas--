package service

import (
	"context"
	"encoding/base64"
	"strings"
)

type providerRequestKindKey struct{}

func withProviderRequestKind(ctx context.Context, requestKind string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, providerRequestKindKey{}, strings.TrimSpace(requestKind))
}

func providerRequestKindFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	kind, _ := ctx.Value(providerRequestKindKey{}).(string)
	return strings.TrimSpace(kind)
}

func dataURL(mimeType string, data []byte) string {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + strings.Split(mimeType, ";")[0] + ";base64," + base64.StdEncoding.EncodeToString(data)
}
