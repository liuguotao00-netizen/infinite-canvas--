package admin

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

func (endpoints Endpoints) AdminChannelModelsHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	report, err := endpoints.AdminChannelModelsUseCases.GetAdminChannelModelHealth(user, r.URL.Query().Get("channelId"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, report)
}

func (endpoints Endpoints) AdminChannelProtocolSuggestion(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	result, err := endpoints.AdminChannelModelsUseCases.AdminChannelProtocolSuggestion(user, strings.TrimSpace(channelID), r.URL.Query().Get("providerModelKey"), r.URL.Query().Get("capability"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminChannelModelBindableProtocols(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	items, err := endpoints.AdminChannelModelsUseCases.AdminListChannelModelBindableProtocols(user, r.URL.Query().Get("capability"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, channelModelBindableProtocolsResponse{Protocols: items})
}

func (endpoints Endpoints) AdminAllChannelModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	items, err := endpoints.AdminChannelModelsUseCases.AdminAllChannelModels(user, parseAdminChannelModelsQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminChannelModelsResponse{Models: items})
}

func parseAdminChannelModelsQuery(r *http.Request) channelssvc.AdminChannelModelsListQuery {
	query := channelssvc.AdminChannelModelsListQuery{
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

func (endpoints Endpoints) AdminGetChannelModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	item, err := endpoints.AdminChannelModelsUseCases.AdminGetChannelModel(user, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (endpoints Endpoints) AdminCreateChannelModel(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body channelssvc.AdminChannelModelSaveInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	detail, err := endpoints.AdminChannelModelsUseCases.AdminCreateChannelModel(user, strings.TrimSpace(channelID), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, detail)
}

func (endpoints Endpoints) AdminPatchChannelModel(w http.ResponseWriter, r *http.Request, channelID string, modelID string) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body channelssvc.AdminChannelModelSaveInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	detail, err := endpoints.AdminChannelModelsUseCases.AdminPatchChannelModel(user, strings.TrimSpace(channelID), strings.TrimSpace(modelID), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, detail)
}

func (endpoints Endpoints) AdminDeleteChannelModel(w http.ResponseWriter, r *http.Request, channelID string, modelID string) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	deleted, err := endpoints.AdminChannelModelsUseCases.DeleteAdminChannelModels(user, strings.TrimSpace(channelID), []string{strings.TrimSpace(modelID)})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedCountResponse{Deleted: deleted})
}

func (endpoints Endpoints) AdminBatchDeleteChannelModels(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		ModelIDs []string `json:"modelIds"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	deleted, err := endpoints.AdminChannelModelsUseCases.DeleteAdminChannelModels(user, strings.TrimSpace(channelID), body.ModelIDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedCountResponse{Deleted: deleted})
}

func (endpoints Endpoints) AdminTestChannelModel(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body channelssvc.AdminChannelModelSaveInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.AdminChannelModelsUseCases.TestAdminChannelModel(r.Context(), user, strings.TrimSpace(channelID), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminSetChannelModelEnabled(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	detail, err := endpoints.AdminChannelModelsUseCases.AdminSetChannelModelEnabled(user, strings.TrimSpace(id), body.Enabled)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, detail)
}

func (endpoints Endpoints) AdminChannelCatalogStatus(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	status, err := endpoints.AdminChannelModelsUseCases.AdminChannelCatalogStatus(user, strings.TrimSpace(channelID))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, status)
}

func (endpoints Endpoints) AdminFetchChannelCatalog(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	diff, err := endpoints.AdminChannelModelsUseCases.ReadAdminChannelCatalog(user, strings.TrimSpace(channelID))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, diff)
}

func (endpoints Endpoints) AdminImportChannelModels(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Models []string `json:"models"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.AdminChannelModelsUseCases.ImportAdminChannelModels(user, strings.TrimSpace(channelID), body.Models)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminSetChannelRetiredModels(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Models []string `json:"models"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	models, err := endpoints.AdminChannelModelsUseCases.AdminSetChannelRetiredModels(user, strings.TrimSpace(channelID), body.Models)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, channelRetiredModelsResponse{Models: models})
}

func (endpoints Endpoints) AdminBatchUpdateAllChannelModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var body struct {
		Models []channelssvc.BatchChannelModelUpdate `json:"models"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	updated, err := endpoints.AdminChannelModelsUseCases.BatchUpdateAdminAllChannelModels(user, body.Models)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, channelModelsUpdatedResponse{Updated: updated})
}
