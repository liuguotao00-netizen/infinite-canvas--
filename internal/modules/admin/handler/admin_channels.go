package admin

import (
	"net/http"
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/httpx"
)

type adminChannelsListResponse struct {
	Channels []channelssvc.AdminChannelView `json:"channels"`
}

type adminChannelDeletedResponse struct {
	Deleted bool `json:"deleted"`
}

type adminChannelExportRequest struct {
	ChannelIDs []string `json:"channelIds,omitempty"`
}

type adminModelGroupOrderRequest struct {
	Order []string `json:"order"`
}

// AdminListChannels 列出全部未软删系统渠道（GET /api/admin/channels）。
func (endpoints Endpoints) AdminListChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	items, err := endpoints.AdminChannelModelsUseCases.AdminListChannels(user.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if items == nil {
		items = []channelssvc.AdminChannelView{}
	}
	httpx.OK(w, adminChannelsListResponse{Channels: items})
}

// AdminCreateChannel 单条新建系统渠道（POST /api/admin/channels）。
func (endpoints Endpoints) AdminCreateChannel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body channelssvc.AdminChannelCreateInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	created, err := endpoints.AdminChannelModelsUseCases.AdminCreateChannel(user.Actor(), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, created)
}

// AdminUpdateChannel 基于乐观锁单条更新系统渠道（PATCH /api/admin/channels/:id）。
func (endpoints Endpoints) AdminUpdateChannel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body channelssvc.AdminChannelUpdateInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	updated, err := endpoints.AdminChannelModelsUseCases.AdminUpdateChannel(user.Actor(), strings.TrimSpace(id), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, updated)
}

// AdminDeleteChannel 单条软删渠道并清空密钥（DELETE /api/admin/channels/:id）。
func (endpoints Endpoints) AdminDeleteChannel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	if err := endpoints.AdminChannelModelsUseCases.AdminDeleteChannel(user.Actor(), strings.TrimSpace(id)); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminChannelDeletedResponse{Deleted: true})
}

// AdminDuplicateChannel 深拷贝系统渠道与旗下模型配置（POST /api/admin/channels/:id/duplicate）。
func (endpoints Endpoints) AdminDuplicateChannel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	duplicated, err := endpoints.AdminChannelModelsUseCases.AdminDuplicateChannel(user.Actor(), strings.TrimSpace(id))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, duplicated)
}

// AdminExportChannels 无密钥导出系统渠道 JSON 配置（POST /api/admin/channels/export）。
func (endpoints Endpoints) AdminExportChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body adminChannelExportRequest
	if err := httpx.DecodeOptionalJSON(w, r, &body); err != nil {
		return
	}
	exported, err := endpoints.AdminChannelModelsUseCases.AdminExportChannels(user.Actor(), body.ChannelIDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, exported)
}

// AdminImportChannels 安全增量导入无密钥渠道 JSON（POST /api/admin/channels/import）。
func (endpoints Endpoints) AdminImportChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body channelssvc.AdminChannelExportPayload
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.AdminChannelModelsUseCases.AdminImportChannels(user.Actor(), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminGetModelGroupOrder 读取后台与前台自定义分组排序（GET /api/admin/channels/model-group-order）。
func (endpoints Endpoints) AdminGetModelGroupOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	cfg, err := endpoints.AdminChannelModelsUseCases.AdminModelGroupOrder(user.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, cfg)
}

// AdminSaveModelGroupOrder 保存后台分组排序（PUT /api/admin/channels/model-group-order）。
func (endpoints Endpoints) AdminSaveModelGroupOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body adminModelGroupOrderRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	cfg, err := endpoints.AdminChannelModelsUseCases.SaveAdminModelGroupOrder(user.Actor(), body.Order)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, cfg)
}

// AdminSaveDisplayGroupOrder 保存前台一级目录分组排序（PUT /api/admin/channels/display-group-order）。
func (endpoints Endpoints) AdminSaveDisplayGroupOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body adminModelGroupOrderRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	cfg, err := endpoints.AdminChannelModelsUseCases.SaveAdminDisplayGroupOrder(user.Actor(), body.Order)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, cfg)
}
