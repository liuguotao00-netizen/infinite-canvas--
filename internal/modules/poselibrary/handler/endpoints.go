// Package handler 提供 poselibrary 模块的用户侧与管理端 HTTP 端点，仅负责解码、鉴权提取、审计记录与统一信封响应。
package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

// UseCases 抽象 poselibrary 端点所需的业务用例与上下文注入能力。
type UseCases struct {
	CurrentActor func(ctx context.Context) (userID string, isAdmin bool, ok bool)
	RecordAudit  func(ctx context.Context, action, targetType, targetID, summary string, metadata map[string]any)

	Catalog              func(ctx context.Context, query dto.CatalogQuery) (dto.CatalogPage, error)
	ReadItemFileWithETag func(ctx context.Context, isAdmin bool, id, variant, ifNoneMatch string) (dto.ItemFileData, error)
	CopyToUserResources  func(ctx context.Context, userID string, isAdmin bool, req dto.CopyRequest) (dto.CopyResponse, error)

	AdminList        func(ctx context.Context, query dto.AdminQuery) (dto.AdminPage, error)
	CreateCustomItem func(ctx context.Context, req dto.CreateItemRequest) (dto.AdminItem, error)
	UpdateItem       func(ctx context.Context, id string, req dto.UpdateItemRequest) (dto.AdminItem, error)
	DeleteItem       func(ctx context.Context, id string) (dto.AdminItem, error)
	Bulk             func(ctx context.Context, req dto.BulkRequest) (dto.BulkResult, error)
	PreviewImport    func(ctx context.Context, req dto.ImportPreviewRequest) (dto.ImportPreviewResult, error)
	Import           func(ctx context.Context, req dto.ImportRequest) (dto.ImportResult, error)
	SyncImages       func(ctx context.Context, req dto.SyncRequest) (dto.SyncResult, error)
}

// Endpoints 暴露给 transport/router 挂载。
type Endpoints struct {
	UseCases
}

func (e Endpoints) requireActor(w http.ResponseWriter, r *http.Request) (string, bool, bool) {
	if e.CurrentActor == nil {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return "", false, false
	}
	uid, isAdmin, ok := e.CurrentActor(r.Context())
	if !ok || strings.TrimSpace(uid) == "" {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return "", false, false
	}
	return strings.TrimSpace(uid), isAdmin, true
}

func (e Endpoints) audit(ctx context.Context, action string, targetType audit.TargetType, targetID, summary string, metadata map[string]any) {
	if e.RecordAudit != nil {
		e.RecordAudit(ctx, action, string(targetType), targetID, summary, metadata)
	}
}

// ==================== 用户侧端点 ====================

func (e Endpoints) UserCatalog(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := e.requireActor(w, r); !ok {
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(q.Get("pageSize")))
	res, err := e.Catalog(r.Context(), dto.CatalogQuery{
		Keyword:  strings.TrimSpace(q.Get("keyword")),
		System:   strings.TrimSpace(q.Get("system")),
		Category: strings.TrimSpace(q.Get("category")),
		Angle:    strings.TrimSpace(q.Get("angle")),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserItemFile(w http.ResponseWriter, r *http.Request, id string) {
	_, isAdmin, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	variant := strings.TrimSpace(r.URL.Query().Get("variant"))
	ifNoneMatch := strings.TrimSpace(r.Header.Get("If-None-Match"))
	fileData, err := e.ReadItemFileWithETag(r.Context(), isAdmin, id, variant, ifNoneMatch)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if fileData.Body != nil {
		defer fileData.Body.Close()
	}
	if fileData.ETag != "" {
		w.Header().Set("ETag", fileData.ETag)
		if fileData.NotModified || ifNoneMatch == fileData.ETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.Header().Set("Content-Type", fileData.MimeType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if fileData.Body != nil {
		if fileData.ContentLength > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(fileData.ContentLength, 10))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, fileData.Body)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(fileData.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(fileData.Data)
}

func (e Endpoints) UserCopy(w http.ResponseWriter, r *http.Request) {
	uid, isAdmin, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.CopyRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.CopyToUserResources(r.Context(), uid, isAdmin, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// ==================== 管理端端点 ====================

func (e Endpoints) AdminList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(q.Get("pageSize")))
	res, err := e.UseCases.AdminList(r.Context(), dto.AdminQuery{
		Keyword:   strings.TrimSpace(q.Get("keyword")),
		SourceKey: strings.TrimSpace(q.Get("source")),
		System:    strings.TrimSpace(q.Get("system")),
		Status:    strings.TrimSpace(q.Get("status")),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) AdminCreateItem(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxImageBytes+(1<<20))
	if err := r.ParseMultipartForm(service.MaxImageBytes); err != nil {
		httpx.FailError(w, kernel.BadRequest("上传表单解析失败或文件超过 20 MB 限制"))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		httpx.FailError(w, kernel.BadRequest("请上传姿势图片文件"))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, service.MaxImageBytes+1))
	if err != nil {
		httpx.FailError(w, kernel.BadRequest("读取上传文件失败"))
		return
	}
	if int64(len(data)) > service.MaxImageBytes {
		httpx.FailError(w, kernel.BadRequest("姿势图不能超过 20 MB"))
		return
	}

	item, err := e.CreateCustomItem(r.Context(), dto.CreateItemRequest{
		Name:     r.FormValue("name"),
		System:   r.FormValue("system"),
		Category: r.FormValue("category"),
		Angle:    r.FormValue("angle"),
		Code:     r.FormValue("code"),
		Keywords: r.FormValue("keywords"),
		GroupKey: r.FormValue("groupKey"),
		Data:     data,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "pose_library.item.create", audit.TargetTypePoseLibraryItem, item.ID, "新增姿势参考图："+item.Name, map[string]any{
		"system":   item.System,
		"category": item.Category,
		"angle":    item.Angle,
	})
	httpx.OK(w, item)
}

func (e Endpoints) AdminUpdateItem(w http.ResponseWriter, r *http.Request, id string) {
	var req dto.UpdateItemRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.UpdateItem(r.Context(), id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "pose_library.item.update", audit.TargetTypePoseLibraryItem, item.ID, "更新姿势参考图："+item.Name, map[string]any{
		"system":  item.System,
		"enabled": item.Enabled,
	})
	httpx.OK(w, item)
}

func (e Endpoints) AdminDeleteItem(w http.ResponseWriter, r *http.Request, id string) {
	deleted, err := e.DeleteItem(r.Context(), id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "pose_library.item.delete", audit.TargetTypePoseLibraryItem, deleted.ID, "删除姿势参考图："+deleted.Name, map[string]any{
		"sourceKey": deleted.SourceKey,
		"system":    deleted.System,
	})
	httpx.OK(w, true)
}

func (e Endpoints) AdminBulk(w http.ResponseWriter, r *http.Request) {
	var req dto.BulkRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.Bulk(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	targetID := strings.TrimSpace(req.SourceKey)
	if targetID == "" {
		targetID = strings.TrimSpace(req.System)
	}
	e.audit(r.Context(), "pose_library.system.bulk", audit.TargetTypePoseLibrarySource, targetID,
		fmt.Sprintf("姿势库体系批量操作（%s）：%s，影响 %d 条", req.Action, req.System, res.Affected),
		map[string]any{
			"action":    req.Action,
			"sourceKey": req.SourceKey,
			"system":    req.System,
			"affected":  res.Affected,
		})
	httpx.OK(w, res)
}

func (e Endpoints) AdminImportPreview(w http.ResponseWriter, r *http.Request) {
	var req dto.ImportPreviewRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, service.MaxImportBytes+(1<<20)); err != nil {
		return
	}
	res, err := e.PreviewImport(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) AdminImport(w http.ResponseWriter, r *http.Request) {
	var req dto.ImportRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, service.MaxImportBytes+(1<<20)); err != nil {
		return
	}
	res, err := e.Import(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "pose_library.source.import", audit.TargetTypePoseLibrarySource, res.Source.Key,
		fmt.Sprintf("导入姿势库来源 %s：新增 %d，更新 %d，跳过 %d", res.Source.Name, res.Created, res.Updated, res.Skipped),
		map[string]any{
			"format":  res.Format,
			"created": res.Created,
			"updated": res.Updated,
			"skipped": res.Skipped,
			"systems": req.Systems,
		})
	httpx.OK(w, res)
}

func (e Endpoints) AdminSync(w http.ResponseWriter, r *http.Request) {
	var req dto.SyncRequest
	if err := httpx.DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.SyncImages(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "pose_library.sync", audit.TargetTypePoseLibrarySource, "sync",
		fmt.Sprintf("同步姿势库图片：处理 %d，成功 %d，失败 %d", res.Processed, res.Succeeded, res.Failed),
		map[string]any{
			"processed":   res.Processed,
			"succeeded":   res.Succeeded,
			"failed":      res.Failed,
			"retryFailed": req.RetryFailed,
		})
	httpx.OK(w, res)
}
