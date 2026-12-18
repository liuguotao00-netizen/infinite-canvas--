package handler

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

// ResourceFile 影策同构：GET/HEAD /api/resources/:id/file
// 公网对象存储资源会 302 到预签名直链；proxy=1 强制流式代理，download=1 走下载用途。
func ResourceFile(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok || strings.TrimSpace(user.ID) == "" {
		FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	lookupUserID := user.ID
	if user.Role == model.UserRoleAdmin {
		// 管理端存储资源预览/下载可读取任意用户资源；/api/resources 路由仍要求已登录。
		lookupUserID = ""
	}
	resource, err := service.GetReadyResource(lookupUserID, id)
	if err != nil {
		FailError(w, err)
		return
	}
	q := r.URL.Query()
	download := strings.TrimSpace(q.Get("download")) == "1"
	forceProxy := strings.TrimSpace(q.Get("proxy")) == "1"
	access, err := service.ResolveResourceFileAccess(resource, download, forceProxy, q.Get("variant"))
	if err != nil {
		FailError(w, err)
		return
	}
	if access.Delivery == service.ResourceAccessDeliveryOrigin {
		http.Redirect(w, r, access.URL, http.StatusFound)
		return
	}
	writeResourceStream(w, r, resource, string(access.ActualVariant), download || access.FallbackReason == "attachment_required", "private, max-age=31536000, immutable")
}

// PublicResourceFile 供应商签名拉取：GET/HEAD /api/public/resources/:id/file
func PublicResourceFile(w http.ResponseWriter, r *http.Request, id string) {
	q := r.URL.Query()
	resource, err := service.GetPublicReadyResource(id, q.Get("expires"), q.Get("signature"), q.Get("variant"))
	if err != nil {
		FailError(w, err)
		return
	}
	download := strings.TrimSpace(q.Get("download")) == "1"
	access, err := service.ResolveResourceFileAccess(resource, download, true, q.Get("variant"))
	if err != nil {
		FailError(w, err)
		return
	}
	attachment := download || access.FallbackReason == "attachment_required"
	if attachment {
		writeResourceStream(w, r, resource, string(access.ActualVariant), true, "private, max-age=300")
		return
	}
	writeResourceStream(w, r, resource, string(access.ActualVariant), false, "private, max-age=300")
}

// writeResourceFile 供内部管理端媒体预览复用：按统一访问策略决定实际变体与附件响应。
func writeResourceFile(w http.ResponseWriter, r *http.Request, resource model.Resource, cacheControl string) {
	q := r.URL.Query()
	download := strings.TrimSpace(q.Get("download")) == "1"
	access, err := service.ResolveResourceFileAccess(resource, download, true, q.Get("variant"))
	if err != nil {
		FailError(w, err)
		return
	}
	writeResourceStream(w, r, resource, string(access.ActualVariant), download || access.FallbackReason == "attachment_required", cacheControl)
}

func writeResourceStream(w http.ResponseWriter, r *http.Request, resource model.Resource, variant string, attachment bool, cacheControl string) {
	stream, err := service.OpenResourceFile(resource, variant, r.Header.Get("Range"))
	if err != nil {
		FailError(w, err)
		return
	}
	defer stream.Body.Close()
	mimeType := firstNonEmptyHeader(stream.MimeType, resource.MimeType, "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", mimeType)
		if stream.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
		} else {
			w.Header().Set("Content-Length", strconv.FormatInt(resource.Size, 10))
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", cacheControl)
		if attachment {
			w.Header().Set("Content-Disposition", attachmentDisposition(service.ResourceDownloadName(resource)))
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", cacheControl)
	if attachment {
		w.Header().Set("Content-Disposition", attachmentDisposition(service.ResourceDownloadName(resource)))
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

func attachmentDisposition(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "download"
	}
	if value := mime.FormatMediaType("attachment", map[string]string{"filename": name}); value != "" {
		return value
	}
	return `attachment; filename="download"`
}
