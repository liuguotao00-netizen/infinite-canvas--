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
	"mfncanvas/internal/shared/userprincipal"
)

// UseCases 抽象 knowledge 端点所需的业务用例，由 bootstrap 注入以保持零跨模块耦合。
type UseCases struct {
	CurrentActor func(ctx context.Context) (userprincipal.Actor, bool)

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
	SetSystemSourceEnabled func(ctx context.Context, actor userprincipal.Actor, sourceID string, enabled bool) (dto.SourceItem, error)
	ResyncBuiltinBundle    func(ctx context.Context, actor userprincipal.Actor) (dto.BootstrapSummary, error)
	QueryAdminEntries      func(ctx context.Context, req dto.AdminEntryPageRequest) (dto.AdminEntryPageResponse, error)
	CreateAdminEntry       func(ctx context.Context, actor userprincipal.Actor, req dto.AdminCreateEntryRequest) (dto.EntryItem, error)
	UpdateAdminEntry       func(ctx context.Context, actor userprincipal.Actor, entryID string, req dto.AdminUpdateEntryRequest) (dto.EntryItem, error)
	DeleteAdminEntry       func(ctx context.Context, actor userprincipal.Actor, entryID string) error
	ReviewSystemEntry      func(ctx context.Context, actor userprincipal.Actor, entryID, status string) (dto.EntryItem, error)
	BrowseAdminCategories  func(req dto.AdminCategoryPageRequest) (dto.AdminCategoryPageResponse, error)
	ImportAdminEntries     func(ctx context.Context, actor userprincipal.Actor, req dto.AdminImportEntriesRequest) (dto.AdminImportEntriesResponse, error)
}

// Endpoints 暴露给 transport/router 挂载。
type Endpoints struct {
	UseCases
}

func (e Endpoints) requireActor(w http.ResponseWriter, r *http.Request) (userprincipal.Actor, bool) {
	if e.CurrentActor == nil {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return userprincipal.Actor{}, false
	}
	actor, ok := e.CurrentActor(r.Context())
	if !ok || strings.TrimSpace(actor.ID) == "" {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return userprincipal.Actor{}, false
	}
	actor.ID = strings.TrimSpace(actor.ID)
	return actor, true
}

// ==================== 用户侧端点 ====================

func (e Endpoints) UserListSources(w http.ResponseWriter, r *http.Request) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	res, err := e.ListUserSources(r.Context(), actor.ID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserCreateSource(w http.ResponseWriter, r *http.Request) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.CreateUserSourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.CreateUserSource(r.Context(), actor.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserUpdateSource(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.UpdateUserSourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.UpdateUserSource(r.Context(), actor.ID, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

func (e Endpoints) UserDeleteSource(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	if err := e.DeleteUserSource(r.Context(), actor.ID, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

func (e Endpoints) UserListEntries(w http.ResponseWriter, r *http.Request, sourceID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	items, err := e.ListUserSourceEntries(r.Context(), actor.ID, sourceID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

func (e Endpoints) UserCreateEntries(w http.ResponseWriter, r *http.Request, sourceID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.CreateUserEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	items, err := e.CreateUserEntries(r.Context(), actor.ID, sourceID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

func (e Endpoints) UserUpdateEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.UpdateUserEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.UpdateUserEntry(r.Context(), actor.ID, entryID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (e Endpoints) UserDeleteEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	if err := e.DeleteUserEntry(r.Context(), actor.ID, entryID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

func (e Endpoints) UserListStyles(w http.ResponseWriter, r *http.Request) {
	if _, ok := e.requireActor(w, r); !ok {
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
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.AdminToggleSourceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.SetSystemSourceEnabled(r.Context(), actor, sourceID, req.Enabled)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (e Endpoints) AdminResyncBuiltin(w http.ResponseWriter, r *http.Request) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	summary, err := e.ResyncBuiltinBundle(r.Context(), actor)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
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
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.AdminCreateEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.CreateAdminEntry(r.Context(), actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (e Endpoints) AdminUpdateEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.AdminUpdateEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.UpdateAdminEntry(r.Context(), actor, entryID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (e Endpoints) AdminDeleteEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	if err := e.DeleteAdminEntry(r.Context(), actor, entryID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

func (e Endpoints) AdminReviewEntry(w http.ResponseWriter, r *http.Request, entryID string) {
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.AdminReviewEntryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := e.ReviewSystemEntry(r.Context(), actor, entryID, req.ReviewStatus)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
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
	actor, ok := e.requireActor(w, r)
	if !ok {
		return
	}
	var req dto.AdminImportEntriesRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	res, err := e.ImportAdminEntries(r.Context(), actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}
