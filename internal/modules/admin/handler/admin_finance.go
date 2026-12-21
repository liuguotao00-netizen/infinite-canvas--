package admin

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Endpoints) AdminCreditPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := endpoints.UserFromContext(r.Context()); !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	policy, err := endpoints.AdminFinanceUseCases.GetCreditPolicy()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, policy)
}

func (endpoints Endpoints) AdminSaveCreditPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := endpoints.UserFromContext(r.Context()); !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var policy CreditPolicy
	if err := httpx.DecodeJSON(w, r, &policy); err != nil {
		return
	}
	saved, err := endpoints.AdminFinanceUseCases.SaveCreditPolicy(policy)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, saved)
}
