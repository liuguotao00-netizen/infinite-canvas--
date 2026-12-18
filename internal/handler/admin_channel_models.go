package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/service"
)

func AdminChannelModelsHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	report, err := service.GetAdminChannelModelHealth(user, r.URL.Query().Get("channelId"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, report)
}

func AdminChannelProtocolSuggestion(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	result, err := service.AdminChannelProtocolSuggestion(user, strings.TrimSpace(channelID), r.URL.Query().Get("providerModelKey"), r.URL.Query().Get("capability"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminChannelModelBindableProtocols(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	items, err := service.AdminListChannelModelBindableProtocols(user, r.URL.Query().Get("capability"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, channelModelBindableProtocolsResponse{Protocols: items})
}

func AdminAllChannelModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	items, err := service.AdminAllChannelModels(user, parseAdminChannelModelsQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, adminChannelModelsResponse{Models: items})
}

func parseAdminChannelModelsQuery(r *http.Request) service.AdminChannelModelsListQuery {
	query := service.AdminChannelModelsListQuery{
		ChannelID:  strings.TrimSpace(r.URL.Query().Get("channelId")),
		Capability: strings.TrimSpace(r.URL.Query().Get("capability")),
		Keyword:    strings.TrimSpace(r.URL.Query().Get("q")),
	}
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("enabled"))) {
	case "1", "true", "yes":
		enabled := true
		query.Enabled = &enabled
	case "0", "false", "no":
		disabled := false
		query.Enabled = &disabled
	}
	return query
}

func AdminGetChannelModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	item, err := service.AdminGetChannelModel(user, id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminCreateChannelModel(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body service.AdminChannelModelSaveInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	item, err := service.AdminCreateChannelModel(user, channelID, body)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminPatchChannelModel(w http.ResponseWriter, r *http.Request, channelID, modelID string) {
	if r.Method != http.MethodPatch {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body service.AdminChannelModelSaveInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	item, err := service.AdminPatchChannelModel(user, channelID, modelID, body)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminDeleteChannelModel(w http.ResponseWriter, r *http.Request, channelID, modelID string) {
	if r.Method != http.MethodDelete {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	deleted, err := service.DeleteAdminChannelModels(user, channelID, []string{modelID})
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, deletedCountResponse{Deleted: deleted})
}

func AdminBatchDeleteChannelModels(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		ModelIDs []string `json:"modelIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	deleted, err := service.DeleteAdminChannelModels(user, channelID, body.ModelIDs)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, deletedCountResponse{Deleted: deleted})
}

func AdminTestChannelModel(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body service.AdminChannelModelSaveInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	result, err := service.TestAdminChannelModel(r.Context(), user, channelID, body)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSetChannelModelEnabled(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPatch && r.Method != http.MethodPut && r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	item, err := service.AdminSetChannelModelEnabled(user, id, body.Enabled)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminChannelCatalogStatus(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	item, err := service.AdminChannelCatalogStatus(user, channelID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminFetchChannelCatalog(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	item, err := service.ReadAdminChannelCatalog(user, channelID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminImportChannelModels(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Models []string `json:"models"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	item, err := service.ImportAdminChannelModels(user, channelID, body.Models)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminSetChannelRetiredModels(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Models []string `json:"models"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	models, err := service.AdminSetChannelRetiredModels(user, channelID, body.Models)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, channelRetiredModelsResponse{Models: models})
}

func AdminBatchUpdateAllChannelModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Models []service.BatchChannelModelUpdate `json:"models"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	updated, err := service.BatchUpdateAdminAllChannelModels(user, body.Models)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, channelModelsUpdatedResponse{Updated: updated})
}
