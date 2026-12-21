package service

import (
	"context"

	"strings"
)

// UploadedStorageObject 上传存储对象返回结果。
type UploadedStorageObject struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	StorageKey string `json:"storageKey"`
	Bytes      int64  `json:"bytes"`
	MimeType   string `json:"mimeType"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// UploadMediaMeta 对齐影策：上传时由前端上报的媒体规格。
type UploadMediaMeta struct {
	Width      int
	Height     int
	DurationMs int64
}

type idempotencyKeyContextType struct{}

// WithIdempotencyKey 将客户端幂等键传入上传上下文。
func WithIdempotencyKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, idempotencyKeyContextType{}, strings.TrimSpace(key))
}

func HeaderIdempotencyKey(ctx context.Context) string {
	if value, ok := ctx.Value(idempotencyKeyContextType{}).(string); ok {
		return value
	}
	return ""
}
