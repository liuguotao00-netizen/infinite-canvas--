package channels

import (
	"net/http"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/httpx"
)

// AdminGetChannelKeyPool 返回指定渠道的密钥池脱敏列表、熔断状态与健康摘要。
func (endpoints Endpoints) AdminGetChannelKeyPool(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	res, err := endpoints.GatewayUseCases.AdminGetChannelKeyPool(r.Context(), user.Actor(), channelID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// AdminAddChannelKeys 向指定渠道追加单条或多行批量 API Key。
func (endpoints Endpoints) AdminAddChannelKeys(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req channelsdto.ChannelKeyBatchCreateInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 256<<10); err != nil {
		return
	}
	res, err := endpoints.GatewayUseCases.AdminAddChannelKeys(r.Context(), user.Actor(), channelID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// AdminUpdateChannelKey 更新单把 Key 的备注或启停状态。
func (endpoints Endpoints) AdminUpdateChannelKey(w http.ResponseWriter, r *http.Request, channelID, keyID string) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req channelsdto.ChannelKeyUpdateInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 64<<10); err != nil {
		return
	}
	res, err := endpoints.GatewayUseCases.AdminUpdateChannelKey(r.Context(), user.Actor(), channelID, keyID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// AdminDeleteChannelKey 物理删除单把渠道 API Key。
func (endpoints Endpoints) AdminDeleteChannelKey(w http.ResponseWriter, r *http.Request, channelID, keyID string) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	res, err := endpoints.GatewayUseCases.AdminDeleteChannelKey(r.Context(), user.Actor(), channelID, keyID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// AdminRecoverChannelKeys 一键恢复指定渠道下全部自动停用与熔断中的 Key。
func (endpoints Endpoints) AdminRecoverChannelKeys(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	res, err := endpoints.GatewayUseCases.AdminRecoverChannelKeys(r.Context(), user.Actor(), channelID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// AdminProbeChannelKeys 手动触发单渠道全 Key 探活。
func (endpoints Endpoints) AdminProbeChannelKeys(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	res, err := endpoints.GatewayUseCases.AdminProbeChannelKeys(r.Context(), user.Actor(), channelID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// AdminRunChannelMonitor 手动触发一次全站渠道探活巡检。
func (endpoints Endpoints) AdminRunChannelMonitor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req channelsdto.ChannelMonitorRunRequest
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
			return
		}
	}
	res, err := endpoints.GatewayUseCases.AdminRunChannelMonitor(r.Context(), user.Actor(), strings.TrimSpace(req.Mode))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}
