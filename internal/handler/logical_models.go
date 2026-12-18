package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"mfncanvas/internal/service"
)

func PublicLogicalModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	models, err := service.PublicLogicalModelsForUser(user, nil)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, publicLogicalModelsResponse{Models: models})
}

func PublicLogicalModelsAvailable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent service.ModelRequestIntent
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&intent); err != nil {
		Fail(w, "模型能力请求格式错误")
		return
	}
	models, err := service.PublicLogicalModelsForUser(user, &intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, publicLogicalModelsResponse{Models: models})
}

func QuoteLogicalModel(w http.ResponseWriter, r *http.Request, logicalModelID string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent service.ModelRequestIntent
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&intent); err != nil {
		Fail(w, "模型报价请求格式错误")
		return
	}
	quote, err := service.QuoteLogicalModel(user.ID, strings.TrimSpace(logicalModelID), intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, modelQuoteResponse{Quote: quote})
}

func AdminLogicalModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	models, err := service.AdminLogicalModels(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, adminLogicalModelsResponse{Models: models})
}

func AdminSaveLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var req service.LogicalModelRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		Fail(w, "前台模型参数格式错误")
		return
	}
	item, err := service.SaveAdminLogicalModel(actor, strings.TrimSpace(id), req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, adminLogicalModelResponse{Model: item})
}

func AdminDeleteLogicalModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodDelete {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	if err := service.DeleteAdminLogicalModel(actor, strings.TrimSpace(id)); err != nil {
		FailError(w, err)
		return
	}
	OK(w, okResponse{OK: true})
}

func AdminSimulateLogicalModelRoute(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var intent service.ModelRequestIntent
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&intent); err != nil {
		Fail(w, "路由模拟请求格式错误")
		return
	}
	result, err := service.SimulateLogicalModelRoute(actor, strings.TrimSpace(id), intent)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
