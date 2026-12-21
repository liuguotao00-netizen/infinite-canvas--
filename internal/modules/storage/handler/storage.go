package storage

import (
	"io"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/outbound"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
)

func formInt(r *http.Request, key string) int {
	value := strings.TrimSpace(r.FormValue(key))
	if value == "" {
		return 0
	}
	n, _ := strconv.Atoi(value)
	if n < 0 {
		return 0
	}
	return n
}

func formInt64(r *http.Request, key string) int64 {
	value := strings.TrimSpace(r.FormValue(key))
	if value == "" {
		return 0
	}
	n, _ := strconv.ParseInt(value, 10, 64)
	if n < 0 {
		return 0
	}
	return n
}

// StorageConfig 返回公开存储配置。
func (endpoints Endpoints) StorageConfig(w http.ResponseWriter, r *http.Request) {
	config, err := endpoints.StorageUseCases.PublicStorageConfig()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, config)
}

// CurrentUserStorageUsage 返回当前用户在线存储占用。
func (endpoints Endpoints) CurrentUserStorageUsage(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.StorageUseCases.CurrentUserStorageUsage(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminStorageObjects 管理端分页列出存储对象。
func (endpoints Endpoints) AdminStorageObjects(w http.ResponseWriter, r *http.Request) {
	query := httpx.ParseQuery(r)
	query.UserID = strings.TrimSpace(r.URL.Query().Get("userId"))
	if kind := strings.TrimSpace(r.URL.Query().Get("kind")); kind != "" {
		query.Type = kind
	}
	if vendor := strings.TrimSpace(r.URL.Query().Get("provider")); vendor != "" {
		query.Provider = vendor
	}
	result, err := endpoints.StorageUseCases.AdminListStorageObjects(query)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminStorageStats(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.StorageUseCases.AdminStorageStats()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminBatchDeleteStorageObjects 批量删除存储对象（被引用的对象由服务层返回 blocked）。
func (endpoints Endpoints) AdminBatchDeleteStorageObjects(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.StorageUseCases.AdminDeleteStorageObjects(request.IDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminTestStorageProvider 测试对象存储连接并返回绑定 Host/过期/密钥摘要的测试票据。
func (endpoints Endpoints) AdminTestStorageProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Index    int                         `json:"index"`
		Provider *storagedto.StorageProvider `json:"provider"`
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.StorageUseCases.TestAdminStorageProvider(r.Context(), request.Index, request.Provider)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminMeasureStorageProvider 测量对象存储容量（只读探测）。
func (endpoints Endpoints) AdminMeasureStorageProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Index    int                         `json:"index"`
		Provider *storagedto.StorageProvider `json:"provider"`
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.StorageUseCases.MeasureAdminStorageProvider(r.Context(), request.Index, request.Provider)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// UploadFile 普通 multipart 上传入口（上限显式配置为 MaxUploadFileBytes + 1 MiB 表单开销）。
func (endpoints Endpoints) UploadFile(w http.ResponseWriter, r *http.Request) {
	maxBytes, err := endpoints.StorageUseCases.MaxUploadFileBytes()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if maxBytes <= 0 {
		httpx.FailWithStatus(w, http.StatusInternalServerError, "上传上限配置无效")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Fail(w, "缺少上传文件或文件超过大小限制")
		return
	}
	defer file.Close()
	meta := storagesvc.UploadMediaMeta{Width: formInt(r, "width"), Height: formInt(r, "height"), DurationMs: formInt64(r, "durationMs")}
	ctx := storagesvc.WithIdempotencyKey(r.Context(), r.Header.Get("X-Idempotency-Key"))
	result, err := endpoints.StorageUseCases.UploadStorageObjectFromReader(ctx, header.Filename, header.Header.Get("Content-Type"), header.Size, file, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

const (
	proxyImageMaxBytes = 10 << 20
	proxyImageTimeout  = 15 * time.Second
)

// proxyImageExtension 仅允许安全栅格图片；明确排除 SVG/HTML/脚本等可执行内容，防止开放代理与同源 XSS。
func proxyImageExtension(mimeType string) (string, bool) {
	switch mimeType {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/gif":
		return ".gif", true
	case "image/webp":
		return ".webp", true
	case "image/bmp":
		return ".bmp", true
	case "image/avif":
		return ".avif", true
	default:
		return "", false
	}
}

// ProxyImage 代理远程图片：必须登录、走统一安全出站客户端、限制大小/超时并按内容嗅探类型。
func (endpoints Endpoints) ProxyImage(pool *outbound.Pool, w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok || user.ID == "" {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	targetURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if targetURL == "" {
		httpx.Fail(w, "url 参数不能为空")
		return
	}
	parsed, err := outbound.ValidateOutboundURL(targetURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		httpx.Fail(w, "无效的 url 或目标地址不允许访问")
		return
	}
	client := pool.OutboundHTTPClient(proxyImageTimeout)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsed.String(), nil)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		httpx.FailWithStatus(w, http.StatusBadGateway, "代理图片请求失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		httpx.FailWithStatus(w, http.StatusBadGateway, "代理图片请求失败")
		return
	}
	// 多读 1 字节用于识别超限，避免将任意大响应体读入内存。
	data, err := io.ReadAll(io.LimitReader(resp.Body, proxyImageMaxBytes+1))
	if err != nil {
		httpx.FailWithStatus(w, http.StatusBadGateway, "代理图片请求失败")
		return
	}
	if len(data) == 0 {
		httpx.FailWithStatus(w, http.StatusBadGateway, "代理图片内容为空")
		return
	}
	if len(data) > proxyImageMaxBytes {
		httpx.FailWithStatus(w, http.StatusRequestEntityTooLarge, "图片体积超过限制")
		return
	}
	detected := mimetype.Detect(data)
	mimeType := detected.String()
	ext, allowed := proxyImageExtension(mimeType)
	if !allowed {
		httpx.FailWithStatus(w, http.StatusUnsupportedMediaType, "仅支持安全的栅格图片")
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `inline; filename="image`+ext+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
