package channels

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

// PublicLogicalModels 返回当前用户可用的前台逻辑模型。
func (endpoints Endpoints) PublicLogicalModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	models, err := endpoints.LogicalModelsUseCases.PublicLogicalModelsForUser(user, nil)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, publicLogicalModelsResponse{Models: models})
}

// PublicLogicalModelsAvailable 按能力意图筛选可用逻辑模型。
func (endpoints Endpoints) PublicLogicalModelsAvailable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var intent channelssvc.ModelRequestIntent
	if err := httpx.DecodeJSONWithLimit(w, r, &intent, 1<<20); err != nil {
		return
	}
	models, err := endpoints.LogicalModelsUseCases.PublicLogicalModelsForUser(user, &intent)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, publicLogicalModelsResponse{Models: models})
}

// QuoteLogicalModel 对逻辑模型发起报价。
func (endpoints Endpoints) QuoteLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var intent channelssvc.ModelRequestIntent
	if err := httpx.DecodeJSONWithLimit(w, r, &intent, 1<<20); err != nil {
		return
	}
	quoted, err := endpoints.LogicalModelsUseCases.QuoteLogicalModel(user.ID, strings.TrimSpace(id), intent)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, modelQuoteResponse{Quote: quoted})
}

// AdminLogicalModels 管理端列出全部逻辑模型。
func (endpoints Endpoints) AdminLogicalModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	models, err := endpoints.LogicalModelsUseCases.AdminLogicalModels(user)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminLogicalModelsResponse{Models: models})
}

// AdminSaveLogicalModel 管理端新建或更新逻辑模型（id 为空表示新建）。
func (endpoints Endpoints) AdminSaveLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPatch && r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var req channelssvc.LogicalModelRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 4<<20); err != nil {
		return
	}
	model, err := endpoints.LogicalModelsUseCases.SaveAdminLogicalModel(user, strings.TrimSpace(id), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminLogicalModelResponse{Model: model})
}

// AdminDeleteLogicalModel 管理端删除逻辑模型。
func (endpoints Endpoints) AdminDeleteLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if err := endpoints.LogicalModelsUseCases.DeleteAdminLogicalModel(user, strings.TrimSpace(id)); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, okResponse{OK: true})
}

// AdminSimulateLogicalModelRoute 模拟逻辑模型选路结果（只读）。
func (endpoints Endpoints) AdminSimulateLogicalModelRoute(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var intent channelssvc.ModelRequestIntent
	if err := httpx.DecodeJSONWithLimit(w, r, &intent, 1<<20); err != nil {
		return
	}
	result, err := endpoints.LogicalModelsUseCases.SimulateLogicalModelRoute(user, strings.TrimSpace(id), intent)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
