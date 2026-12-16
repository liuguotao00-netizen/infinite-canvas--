package handler

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/model"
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
		// 未带用户时仍允许按 ID 读就绪资源；归属校验在有 user 时生效。
		if userID == "" {
			resource, err = service.GetReadyResource("", id)
		}
		if err != nil {
			FailError(w, err)
			return
		}
	}
	writeResourceFile(w, r, resource, "private, max-age=31536000, immutable")
}

// PublicResourceFile 供应商签名拉取：GET/HEAD /api/public/resources/:id/file
func PublicResourceFile(w http.ResponseWriter, r *http.Request, id string) {
	q := r.URL.Query()
	resource, err := service.GetPublicReadyResource(id, q.Get("expires"), q.Get("signature"), q.Get("variant"))
	if err != nil {
		FailError(w, err)
		return
	}
	writeResourceFile(w, r, resource, "private, max-age=300")
}

func writeResourceFile(w http.ResponseWriter, r *http.Request, resource model.Resource, cacheControl string) {
	variant := strings.TrimSpace(r.URL.Query().Get("variant"))
	stream, err := service.OpenResourceFile(resource, variant, r.Header.Get("Range"))
	if err != nil {
		FailError(w, err)
		return
	}
	defer stream.Body.Close()
	mimeType := firstNonEmptyHeader(stream.MimeType, resource.MimeType, "application/octet-stream")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", mimeType)
		if stream.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
		} else {
			w.Header().Set("Content-Length", strconv.FormatInt(resource.Size, 10))
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", cacheControl)
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", cacheControl)
	if strings.TrimSpace(r.URL.Query().Get("download")) == "1" {
		name := strings.TrimSpace(resource.ObjectKey)
		if idx := strings.LastIndex(name, "/"); idx >= 0 {
			name = name[idx+1:]
		}
		if name == "" {
			name = resource.ID
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`"`)
	}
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

func firstNonEmptyHeader(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
