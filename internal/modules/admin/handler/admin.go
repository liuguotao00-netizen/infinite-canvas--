package admin

import (
	admindto "mfncanvas/internal/modules/admin/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"net/http"
)

type adminBatchDeleteRequest struct {
	IDs []string `json:"ids"`
}

// AdminPromptCategories 列出全部提示词分类。
func (endpoints Endpoints) AdminPromptCategories(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, endpoints.AdminUseCases.ListPromptCategories())
}

// AdminCreatePromptCategory 新建或更新提示词分类。
func (endpoints Endpoints) AdminCreatePromptCategory(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var item admindto.PromptCategory
	if err := httpx.DecodeJSON(w, r, &item); err != nil {
		return
	}
	result, err := endpoints.AdminUseCases.CreatePromptCategory(actor.ID, item)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminDeletePromptCategory 删除指定提示词分类。
func (endpoints Endpoints) AdminDeletePromptCategory(w http.ResponseWriter, r *http.Request, category string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	if err := endpoints.AdminUseCases.DeletePromptCategory(actor.ID, category); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AdminPrompts 管理端分页查询提示词。
func (endpoints Endpoints) AdminPrompts(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.AdminUseCases.ListPrompts(r.Context(), httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSavePrompt 新建或更新单条提示词。
func (endpoints Endpoints) AdminSavePrompt(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var item admindto.Prompt
	if err := httpx.DecodeJSON(w, r, &item); err != nil {
		return
	}
	result, err := endpoints.AdminUseCases.SavePrompt(actor.ID, item)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminDeletePrompts 批量删除提示词。
func (endpoints Endpoints) AdminDeletePrompts(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var request adminBatchDeleteRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if err := endpoints.AdminUseCases.DeletePrompts(actor.ID, request.IDs); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AdminDeletePrompt 删除单条提示词。
func (endpoints Endpoints) AdminDeletePrompt(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	if err := endpoints.AdminUseCases.DeletePrompt(actor.ID, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
