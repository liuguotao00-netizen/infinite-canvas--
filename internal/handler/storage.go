package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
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
func StorageConfig(w http.ResponseWriter, r *http.Request) {
	config, err := service.PublicStorageConfig()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, config)
}

// CurrentUserStorageUsage 返回当前用户在线存储占用。
func CurrentUserStorageUsage(w http.ResponseWriter, r *http.Request) {
	result, err := service.CurrentUserStorageUsage(r.Context())
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

// AdminStorageObjects 管理端分页列出存储对象。
func AdminStorageObjects(w http.ResponseWriter, r *http.Request) {
	query := parseQuery(r)
	query.UserID = strings.TrimSpace(r.URL.Query().Get("userId"))
	if kind := strings.TrimSpace(r.URL.Query().Get("kind")); kind != "" {
		query.Type = kind
	}
	if vendor := strings.TrimSpace(r.URL.Query().Get("provider")); vendor != "" {
		query.Provider = vendor
	}
	result, err := service.AdminListStorageObjects(query)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminStorageStats(w http.ResponseWriter, r *http.Request) {
	result, err := service.AdminStorageStats()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminBatchDeleteStorageObjects(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	result, err := service.AdminDeleteStorageObjects(request.IDs)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}


// UploadFile 上传文件到对象存储。
func UploadFile(w http.ResponseWriter, r *http.Request) {
	file, header, err := r.FormFile("file")
	if err != nil {
		Fail(w, "请选择要上传的文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		FailError(w, err)
		return
	}
	contentType := header.Header.Get("Content-Type")
	if strings.TrimSpace(contentType) == "" {
		contentType = http.DetectContentType(data)
	}
	ctx := service.WithIdempotencyKey(r.Context(), r.Header.Get("X-Idempotency-Key"))
	meta := service.UploadMediaMeta{
		Width:      formInt(r, "width"),
		Height:     formInt(r, "height"),
		DurationMs: formInt64(r, "durationMs"),
	}
	object, err := service.UploadStorageObjectWithProvider(ctx, header.Filename, contentType, data, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, object)
}

// AdminTestStorageProvider 管理员测试对象存储连接。
func AdminTestStorageProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Index    int                    `json:"index"`
		Provider *model.StorageProvider `json:"provider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "配置内容格式错误")
		return
	}
	result, err := service.TestAdminStorageProvider(request.Index, request.Provider)
	if err != nil {
		FailError(w, err)
		return
	}
	if !result.OK {
		Fail(w, result.Message)
		return
	}
	OK(w, result)
}

// AdminMeasureStorageProvider 管理员统计存储容量。
func AdminMeasureStorageProvider(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Index    int                    `json:"index"`
		Provider *model.StorageProvider `json:"provider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "配置内容格式错误")
		return
	}
	result, err := service.MeasureAdminStorageProvider(request.Index, request.Provider)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

// ProxyImage 代理图片请求（解决跨域和机器人检测问题）。
func ProxyImage(w http.ResponseWriter, r *http.Request) {
	targetURL := r.URL.Query().Get("url")
	if targetURL == "" {
		Fail(w, "url 参数不能为空")
		return
	}
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		Fail(w, "无效的 url")
		return
	}
	client := service.SafeProxyHTTPClient()
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		FailError(w, err)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")

	resp, err := client.Do(req)
	if err != nil {
		FailWithStatus(w, http.StatusBadGateway, "代理图片请求失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		FailWithStatus(w, http.StatusBadGateway, "代理图片请求失败: "+resp.Status)
		return
	}
	contentType := resp.Header.Get("Content-Type")
	isImage := strings.HasPrefix(contentType, "image/")
	var data []byte
	if isImage {
		data, err = io.ReadAll(resp.Body)
		if err != nil {
			FailWithStatus(w, http.StatusBadGateway, "代理图片请求失败")
			return
		}
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(resp.StatusCode)
	if isImage {
		_, _ = w.Write(data)
		return
	}
	_, _ = io.Copy(w, resp.Body)
}
