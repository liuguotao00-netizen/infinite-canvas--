package storage

import (
	"io"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
	assets "mfncanvas/internal/shared/assets"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// ResourceFile GET/HEAD /api/resources/:id/file
// 公网对象存储资源会 302 到预签名直链；proxy=1 强制流式代理，download=1 走下载用途。
func (endpoints Endpoints) ResourceFile(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok || strings.TrimSpace(user.ID) == "" {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var (
		resource storagedto.Resource
		err      error
	)
	if user.Role == "admin" {
		resource, err = endpoints.ResourceUseCases.GetReadyResourceForAdmin(r.Context(), user.ID, id)
	} else {
		resource, err = endpoints.ResourceUseCases.GetReadyResource(r.Context(), user.ID, id)
	}
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	q := r.URL.Query()
	download := strings.TrimSpace(q.Get("download")) == "1"
	forceProxy := strings.TrimSpace(q.Get("proxy")) == "1" || download || r.Method == http.MethodHead
	access, err := endpoints.ResourceUseCases.ResolveResourceFileAccessWithName(resource, download, forceProxy, q.Get("variant"), q.Get("downloadName"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if access.Delivery == storagesvc.ResourceAccessDeliveryOrigin {
		http.Redirect(w, r, access.URL, http.StatusFound)
		return
	}
	endpoints.writeResourceStream(w, r, resource, string(access.ActualVariant), download || access.FallbackReason == "attachment_required", access.DownloadName, "private, max-age=31536000, immutable")
}

// PublicResourceFile 供应商签名拉取：GET/HEAD /api/public/resources/:id/file
func (endpoints Endpoints) PublicResourceFile(w http.ResponseWriter, r *http.Request, id string) {
	q := r.URL.Query()
	resource, err := endpoints.ResourceUseCases.GetPublicReadyResource(r.Context(), id, q.Get("expires"), q.Get("signature"), q.Get("variant"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	download := strings.TrimSpace(q.Get("download")) == "1"
	access, err := endpoints.ResourceUseCases.ResolveResourceFileAccessWithName(resource, download, true, q.Get("variant"), q.Get("downloadName"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	attachment := download || access.FallbackReason == "attachment_required"
	if attachment {
		endpoints.writeResourceStream(w, r, resource, string(access.ActualVariant), true, access.DownloadName, "private, max-age=300")
		return
	}
	endpoints.writeResourceStream(w, r, resource, string(access.ActualVariant), false, "", "private, max-age=300")
}

// PublicEphemeralMedia 按需临时衍生媒体公开流式读取：GET/HEAD /api/public/ephemeral-media/:date/:name
// 经路径正则、防穿越与常量时间 HMAC 验签后流式输出图片内容，绝不落 resources 表或泄露存储键。
func (endpoints Endpoints) PublicEphemeralMedia(w http.ResponseWriter, r *http.Request, dateStr, fileName string) {
	if endpoints.ResourceUseCases.OpenPublicEphemeralMedia == nil {
		httpx.FailError(w, kernel.NotFound("临时媒体访问未启用"))
		return
	}
	q := r.URL.Query()
	stream, err := endpoints.ResourceUseCases.OpenPublicEphemeralMedia(
		r.Context(),
		dateStr,
		fileName,
		q.Get("expires"),
		q.Get("signature"),
	)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if stream.Body != nil {
		defer stream.Body.Close()
	}
	mimeType := kernel.FirstNonEmpty(stream.MimeType, "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	if stream.Size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(stream.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead || stream.Body == nil {
		return
	}
	_, _ = io.Copy(w, stream.Body)
}

// WriteResourceFile 供内部管理端媒体预览复用：按统一访问策略决定实际变体与附件响应。
func (endpoints Endpoints) WriteResourceFile(w http.ResponseWriter, r *http.Request, resource storagedto.Resource, cacheControl string) {
	q := r.URL.Query()
	download := strings.TrimSpace(q.Get("download")) == "1"
	access, err := endpoints.ResourceUseCases.ResolveResourceFileAccessWithName(resource, download, true, q.Get("variant"), q.Get("downloadName"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	endpoints.writeResourceStream(w, r, resource, string(access.ActualVariant), download || access.FallbackReason == "attachment_required", access.DownloadName, cacheControl)
}

func (endpoints Endpoints) writeResourceStream(w http.ResponseWriter, r *http.Request, resource storagedto.Resource, variant string, attachment bool, downloadName string, cacheControl string) {
	var (
		stream storage.ObjectStream
		err    error
	)
	if r.Method == http.MethodHead && endpoints.ResourceUseCases.HeadResourceFile != nil {
		stream, err = endpoints.ResourceUseCases.HeadResourceFile(r.Context(), resource, variant, r.Header.Get("Range"))
	} else {
		stream, err = endpoints.ResourceUseCases.OpenResourceFile(r.Context(), resource, variant, r.Header.Get("Range"))
	}
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if stream.Body != nil {
		defer stream.Body.Close()
	}
	mimeType := kernel.FirstNonEmpty(stream.MimeType, resource.MimeType, "application/octet-stream")
	if !assets.IsInlineMediaType(mimeType) {
		attachment = true
		mimeType = "application/octet-stream"
	}
	status := stream.StatusCode
	if status == 0 {
		status = http.StatusOK
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if stream.AcceptRanges != "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	if stream.ContentRange != "" {
		w.Header().Set("Content-Range", stream.ContentRange)
	}
	if status == http.StatusRequestedRangeNotSatisfiable {
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", cacheControl)
	if attachment {
		w.Header().Set("Content-Disposition", attachmentDisposition(kernel.FirstNonEmpty(downloadName, endpoints.DownloadName(resource))))
	}
	if r.Method == http.MethodHead {
		// 保留 Range/状态语义：HEAD 不写正文，但必须与 GET 的 206/200/416 与长度一致。
		if stream.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
		} else {
			w.Header().Set("Content-Length", strconv.FormatInt(resource.Size, 10))
		}
		w.WriteHeader(status)
		return
	}
	if stream.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
	}
	w.WriteHeader(status)
	if stream.Body != nil {
		_, _ = io.Copy(w, stream.Body)
	}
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
