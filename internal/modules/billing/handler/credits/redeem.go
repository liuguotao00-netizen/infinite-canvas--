package billing

import (
	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// AdminCreateRedeemBatch 管理员创建兑换码批次。
func (endpoints Endpoints) AdminCreateRedeemBatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req billingsvc.CreateRedeemBatchRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.RedeemUseCases.AdminCreateRedeemBatch(actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminRedeemBatches 管理员查看兑换码批次列表。
func (endpoints Endpoints) AdminRedeemBatches(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.RedeemUseCases.AdminListRedeemBatches(actor)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminDisableRedeemBatch 管理员停用兑换码批次。
func (endpoints Endpoints) AdminDisableRedeemBatch(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.RedeemUseCases.AdminDisableRedeemBatch(actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, disabledResponse{Disabled: true})
}

// RedeemCode 当前用户使用兑换码；来源 IP 仅信任 TRUSTED_PROXIES 转发头。
func (endpoints Endpoints) RedeemCode(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	ip := httpx.ClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"))
	result, err := endpoints.RedeemUseCases.RedeemCode(actor, req.Code, ip)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
