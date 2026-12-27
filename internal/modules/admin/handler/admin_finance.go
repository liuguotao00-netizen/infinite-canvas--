package admin

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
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
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	var policy billingdto.CreditPolicy
	if err := httpx.DecodeJSON(w, r, &policy); err != nil {
		return
	}
	saved, err := endpoints.AdminFinanceUseCases.SaveCreditPolicy(user.ID, policy)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, saved)
}
