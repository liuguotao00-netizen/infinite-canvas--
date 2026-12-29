// Package handler 提供 knowledge 模块的用户侧与管理端 HTTP 端点，仅负责解码、鉴权上下文提取与统一信封响应。
package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

// UseCases 抽象 knowledge 端点所需的业务用例，由 bootstrap 注入以保持零跨模块耦合。
type UseCases struct {
	CurrentUserID func(ctx context.Context) (string, bool)
	RecordAudit   func(ctx context.Context, action, targetType, targetID, summary string, metadata map[string]any)

	ListUserSources        func(ctx context.Context, userID string) (dto.UserSourcesResponse, error)
	CreateUserSource       func(ctx context.Context, userID string, req dto.CreateUserSourceRequest) (dto.SourceItem, error)
	UpdateUserSource       func(ctx context.Context, userID, sourceID string, req dto.UpdateUserSourceRequest) (dto.SourceItem, error)
	DeleteUserSource       func(ctx context.Context, userID, sourceID string) error
	ListUserSourceEntries  func(ctx context.Context, userID, sourceID string) ([]dto.EntryItem, error)
	CreateUserEntries      func(ctx context.Context, userID, sourceID string, req dto.CreateUserEntryRequest) ([]dto.EntryItem, error)
	UpdateUserEntry        func(ctx context.Context, userID, entryID string, req dto.UpdateUserEntryRequest) (dto.EntryItem, error)
	DeleteUserEntry        func(ctx context.Context, userID, entryID string) error
	ListActiveStylePresets func(ctx context.Context) ([]dto.StylePresetItem, error)

	GetAdminStats          func(ctx context.Context) (dto.AdminStatsResponse, error)
	SetSystemSourceEnabled func(ctx context.Context, sourceID string, enabled bool) (dto.SourceItem, error)
	ResyncBuiltinBundle    func(ctx context.Context) (dto.BootstrapSummary, error)
	QueryAdminEntries      func(ctx context.Context, req dto.AdminEntryPageRequest) (dto.AdminEntryPageResponse, error)
	CreateAdminEntry       func(ctx context.Context, req dto.AdminCreateEntryRequest) (dto.EntryItem, error)
	UpdateAdminEntry       func(ctx context.Context, entryID string, req dto.AdminUpdateEntryRequest) (dto.EntryItem, error)
	DeleteAdminEntry       func(ctx context.Context, entryID string) error
	ReviewSystemEntry      func(ctx context.Context, entryID, status string) (dto.EntryItem, error)
	BrowseAdminCategories  func(req dto.AdminCategoryPageRequest) (dto.AdminCategoryPageResponse, error)
	ImportAdminEntries     func(ctx context.Context, req dto.AdminImportEntriesRequest) (dto.AdminImportEntriesResponse, error)
}

// Endpoints 暴露给 transport/router 挂载。
type Endpoints struct {
	UseCases
}

func (e Endpoints) requireUserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	if e.CurrentUserID == nil {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return "", false
	}
	uid, ok := e.CurrentUserID(r.Context())
	if !ok || strings.TrimSpace(uid) == "" {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return "", false
	}
	return strings.TrimSpace(uid), true
}

func (e Endpoints) audit(ctx context.Context, action, targetType, targetID, summary string, metadata map[string]any) {
	if e.RecordAudit != nil {
		e.RecordAudit(ctx, action, targetType, targetID, summary, metadata)
	}
}

// ==================== 用户侧端点 ====================

func (e Endpoints) UserListSources(w http.ResponseWriter, r *http.Request) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	res, err := e.ListUserSources(r.Context(), uid)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserCreateSource(w http.ResponseWriter, r *http.Request) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	var req dto.CreateUserSourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.CreateUserSource(r.Context(), uid, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserUpdateSource(w http.ResponseWriter, r *http.Request, id string) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateUserSourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.UpdateUserSource(r.Context(), uid, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserDeleteSource(w http.ResponseWriter, r *http.Request, id string) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	if err := e.DeleteUserSource(r.Context(), uid, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

func (e Endpoints) UserListEntries(w http.ResponseWriter, r *http.Request, sourceID string) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	items, err := e.ListUserSourceEntries(r.Context(), uid, sourceID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

func (e Endpoints) UserCreateEntries(w http.ResponseWriter, r *http.Request, sourceID string) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	var req dto.CreateUserEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	items, err := e.CreateUserEntries(r.Context(), uid, sourceID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

func (e Endpoints) UserUpdateEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateUserEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.UpdateUserEntry(r.Context(), uid, entryID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (e Endpoints) UserDeleteEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	uid, ok := e.requireUserID(w, r)
	if !ok {
		return
	}
	if err := e.DeleteUserEntry(r.Context(), uid, entryID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

func (e Endpoints) UserListStyles(w http.ResponseWriter, r *http.Request) {
	if _, ok := e.requireUserID(w, r); !ok {
		return
	}
	items, err := e.ListActiveStylePresets(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

// ==================== 管理端端点 ====================

func (e Endpoints) AdminStats(w http.ResponseWriter, r *http.Request) {
	res, err := e.GetAdminStats(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) AdminToggleSource(w http.ResponseWriter, r *http.Request, sourceID string) {
	var req dto.AdminToggleSourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.SetSystemSourceEnabled(r.Context(), sourceID, req.Enabled)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	action := "knowledge.source.disable"
	summary := "停用系统知识源：" + item.Name
	if req.Enabled {
		action = "knowledge.source.enable"
		summary = "启用系统知识源：" + item.Name
	}
	e.audit(r.Context(), action, "knowledge_source", item.ID, summary, map[string]any{"enabled": req.Enabled})
	httpx.OK(w, item)
}

func (e Endpoints) AdminResyncBuiltin(w http.ResponseWriter, r *http.Request) {
	summary, err := e.ResyncBuiltinBundle(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "knowledge.bundle.resync", "knowledge_source", "builtin", "手动补齐内置知识库离线包", map[string]any{
		"bundleHash":      summary.BundleHash,
		"sourcesInserted": summary.SourcesInserted,
		"entriesInserted": summary.EntriesInserted,
	})
	httpx.OK(w, summary)
}

func (e Endpoints) AdminListEntries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
	req := dto.AdminEntryPageRequest{
		Keyword:      strings.TrimSpace(q.Get("keyword")),
		Domain:       strings.TrimSpace(q.Get("domain")),
		ReviewStatus: strings.TrimSpace(q.Get("reviewStatus")),
		SourceID:     strings.TrimSpace(q.Get("sourceId")),
		ExpiredOnly:  strings.EqualFold(strings.TrimSpace(q.Get("expiredOnly")), "true"),
		Page:         page,
		Limit:        limit,
	}
	res, err := e.QueryAdminEntries(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) AdminCreateEntry(w http.ResponseWriter, r *http.Request) {
	var req dto.AdminCreateEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.CreateAdminEntry(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "knowledge.entry.create", "knowledge_entry", item.ID, "新建系统知识条目："+item.Title, map[string]any{
		"sourceId": item.SourceID,
		"domain":   item.KnowledgeDomain,
	})
	httpx.OK(w, item)
}

func (e Endpoints) AdminUpdateEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	var req dto.AdminUpdateEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.UpdateAdminEntry(r.Context(), entryID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "knowledge.entry.update", "knowledge_entry", item.ID, "编辑系统知识条目："+item.Title, map[string]any{
		"reviewStatus": item.ReviewStatus,
	})
	httpx.OK(w, item)
}

func (e Endpoints) AdminDeleteEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	if err := e.DeleteAdminEntry(r.Context(), entryID); err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "knowledge.entry.delete", "knowledge_entry", entryID, "删除系统知识条目", nil)
	httpx.OK(w, true)
}

func (e Endpoints) AdminReviewEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	var req dto.AdminReviewEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.ReviewSystemEntry(r.Context(), entryID, req.ReviewStatus)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "knowledge.entry.review", "knowledge_entry", item.ID, "审核系统知识条目："+item.Title, map[string]any{
		"reviewStatus": item.ReviewStatus,
	})
	httpx.OK(w, item)
}

func (e Endpoints) AdminBrowseCategories(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
	res, err := e.BrowseAdminCategories(dto.AdminCategoryPageRequest{
		Parent: strings.TrimSpace(q.Get("parent")),
		Query:  strings.TrimSpace(q.Get("query")),
		Page:   page,
		Limit:  limit,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) AdminImportEntries(w http.ResponseWriter, r *http.Request) {
	var req dto.AdminImportEntriesRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.ImportAdminEntries(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	e.audit(r.Context(), "knowledge.entry.import", "knowledge_source", res.SourceID, "批量导入系统知识条目："+res.SourceName, map[string]any{
		"format":     req.Format,
		"imported":   res.Imported,
		"duplicates": res.Duplicates,
		"skipped":    res.Skipped,
	})
	httpx.OK(w, res)
}
