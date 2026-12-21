package admin

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

// AdminAdjustUserPoolCredits 管理员调整指定用户算力池余额（写审计）。
func (endpoints Endpoints) AdminAdjustUserPoolCredits(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		Pool               string `json:"pool"`
		AmountMicrocredits *int64 `json:"amountMicrocredits"`
		Note               string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if req.AmountMicrocredits == nil {
		httpx.FailWithStatus(w, http.StatusBadRequest, "缺少调账数量 amountMicrocredits")
		return
	}
	pool := CreditPool(strings.TrimSpace(req.Pool))
	if pool == "" {
		pool = CreditPool("general")
	}
	result, err := endpoints.AdminUsersExtraUseCases.AdminAdjustUserPoolCredits(actor, userID, pool, *req.AmountMicrocredits, req.Note)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSetUserGroup 管理员设置用户所属分组（写审计）。
func (endpoints Endpoints) AdminSetUserGroup(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		GroupCode string `json:"groupCode"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.AdminUsersExtraUseCases.AdminSetUserGroup(actor, userID, req.GroupCode)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
