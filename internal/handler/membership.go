package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

func MembershipStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.GetMembershipStatus(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveMembershipSales(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		SalesEnabled bool `json:"salesEnabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminSaveMembershipSales(actor, req.SalesEnabled)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveStorageSales(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		SalesEnabled bool `json:"salesEnabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminSaveStorageSales(actor, req.SalesEnabled)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveMembershipCard(w http.ResponseWriter, r *http.Request, term string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var card model.MembershipCard
	if err := json.NewDecoder(r.Body).Decode(&card); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminSaveMembershipCard(actor, term, card)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
