package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

func AdminCreditPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := service.UserFromContext(r.Context()); !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	policy, err := service.GetCreditPolicy()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, policy)
}

func AdminSaveCreditPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := service.UserFromContext(r.Context()); !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		Fail(w, "请求参数无效")
		return
	}
	var policy model.CreditPolicy
	if err := json.Unmarshal(payload, &policy); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	saved, err := service.SaveCreditPolicy(policy)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, saved)
}

func AdminBillingAutoRefundSetting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	setting, err := service.AdminBillingAutoRefundSetting(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"setting": setting})
}

func AdminSaveBillingAutoRefundSetting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, 16<<10))
	if err != nil {
		Fail(w, "请求参数无效")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	setting, err := service.UpdateAdminBillingAutoRefundSetting(actor, body.Enabled)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"setting": setting})
}

func AdminFinanceKPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := service.UserFromContext(r.Context()); !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	kpi, err := service.AdminFinanceKPI(limit)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, kpi)
}
