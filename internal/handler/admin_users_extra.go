package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

func AdminAdjustUserPoolCredits(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		Pool               string  `json:"pool"`
		Credits            float64 `json:"credits"`
		DeltaCredits       float64 `json:"deltaCredits"`
		AmountMicrocredits *int64  `json:"amountMicrocredits"`
		Note               string  `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	delta := req.Credits
	if req.DeltaCredits != 0 {
		delta = req.DeltaCredits
	}
	result, err := service.AdminAdjustUserPoolCredits(actor, userID, model.CreditPool(strings.TrimSpace(req.Pool)), delta, req.AmountMicrocredits, req.Note)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSetUserGroup(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		GroupCode string `json:"groupCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminSetUserGroup(actor, userID, req.GroupCode)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
