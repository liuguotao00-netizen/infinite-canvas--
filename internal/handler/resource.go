package handler

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/service"
)

// ResourceFile 影策同构：GET/HEAD /api/resources/:id/file
func ResourceFile(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := service.UserFromContext(r.Context())
	userID := ""
	if ok {
		userID = user.ID
	}
	resource, err := service.GetReadyResource(userID, id)
	if err != nil {
		// 未带用户时仍允许按 ID 读就绪资源（与 /api/files 行为对齐）；归属校验在有 user 时生效。
		if userID == "" {
			resource, err = service.GetReadyResource("", id)
		}
		if err != nil {
			FailError(w, err)
			return
		}
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", resource.MimeType)
		w.Header().Set("Content-Length", strconv.FormatInt(resource.Size, 10))
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.WriteHeader(http.StatusOK)
		return
	}
	stream, err := service.OpenResourceRange(resource, r.Header.Get("Range"))
	if err != nil {
		FailError(w, err)
		return
	}
	defer stream.Body.Close()
	w.Header().Set("Content-Type", firstNonEmptyHeader(resource.MimeType, "application/octet-stream"))
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	if stream.AcceptRanges {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	if stream.ContentRange != "" {
		w.Header().Set("Content-Range", stream.ContentRange)
	}
	if stream.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
	}
	if stream.StatusCode != 0 {
		w.WriteHeader(stream.StatusCode)
	}
	_, _ = io.Copy(w, stream.Body)
}

// ResourceInfo 返回资源元数据。
func ResourceInfo(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := service.UserFromContext(r.Context())
	userID := ""
	if ok {
		userID = user.ID
	}
	resource, err := service.GetReadyResource(userID, id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{
		"id": resource.ID, "kind": resource.Kind, "status": resource.Status,
		"mimeType": resource.MimeType, "size": resource.Size, "width": resource.Width, "height": resource.Height,
		"durationMs": resource.DurationMs, "url": service.ResourceFileURL(resource.ID),
		"storageKey": service.ResourceStorageKey(resource.ID),
	})
}

func firstNonEmptyHeader(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
