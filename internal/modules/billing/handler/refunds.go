package handler

import (
	"context"
	"encoding/json"
	"io"
	"mfncanvas/internal/modules/billing/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

type RefundEndpoints struct {
	Refunds service.Refunds
	Actor   func(context.Context) (usersdto.Actor, bool)
}
type billingAutoRefundSettingResponse struct {
	Setting service.RefundSetting `json:"setting"`
}

func (endpoints RefundEndpoints) AdminBillingAutoRefundSetting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.Actor(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	setting, err := endpoints.Refunds.AdminBillingAutoRefundSetting(actor)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, billingAutoRefundSettingResponse{Setting: setting})
}

func (endpoints RefundEndpoints) AdminSaveBillingAutoRefundSetting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := endpoints.Actor(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		httpx.Fail(w, "请求参数无效")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		httpx.Fail(w, "请求参数无效")
		return
	}
	setting, err := endpoints.Refunds.UpdateAdminBillingAutoRefundSetting(actor, body.Enabled)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, billingAutoRefundSettingResponse{Setting: setting})
}
