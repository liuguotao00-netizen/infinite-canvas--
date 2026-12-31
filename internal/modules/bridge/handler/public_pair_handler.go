package handler

import (
	"io"
	"net/http"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	"mfncanvas/internal/platform/httpx"
)

// DownloadSkillMarkdown GET /api/bridge/download/skill.md：公开只读返回动态注入站点域名的 SKILL.md。
func (e Endpoints) DownloadSkillMarkdown(w http.ResponseWriter, r *http.Request) {
	md := bridgesvc.RenderSkillMarkdown(requestPublicOrigin(r))
	h := w.Header()
	h.Set("Content-Type", "text/markdown; charset=utf-8")
	h.Set("Content-Disposition", `inline; filename="SKILL.md"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, md)
}

// DownloadSkillBundle GET /api/bridge/download/skill-bundle.json：公开只读返回模块化多文件 Skill Pack。
func (e Endpoints) DownloadSkillBundle(w http.ResponseWriter, r *http.Request) {
	bundle := bridgesvc.BuildSkillBundle(requestPublicOrigin(r))
	httpx.OK(w, bundle)
}

// CreateDeviceAuthorization POST /api/bridge/device-authorizations：设备端免 Cookie 发起配对码申请。
func (e Endpoints) CreateDeviceAuthorization(w http.ResponseWriter, r *http.Request) {
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.DeviceAuthRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	res, err := app.CreateDeviceAuth(r.Context(), req, httpx.ClientIPFromRequest(r), requestPublicOrigin(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// ExchangeDeviceToken POST /api/bridge/device-authorizations/token：设备端凭 Ed25519 签名轮询兑换访问令牌。
func (e Endpoints) ExchangeDeviceToken(w http.ResponseWriter, r *http.Request) {
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.TokenExchangeRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	res, err := app.ExchangeDeviceToken(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// RefreshDeviceToken POST /api/bridge/device-tokens/refresh：设备端凭 Ed25519 签名轮换令牌（含旧令牌重放熔断）。
func (e Endpoints) RefreshDeviceToken(w http.ResponseWriter, r *http.Request) {
	app, err := e.requireApp()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	var req bridgedto.TokenRefreshRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	res, err := app.RefreshDeviceToken(r.Context(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}
