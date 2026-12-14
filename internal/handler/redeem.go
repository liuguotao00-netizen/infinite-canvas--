package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/service"
)

func AdminCreateRedeemBatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.CreateRedeemBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminCreateRedeemBatch(actor, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminRedeemBatches(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminListRedeemBatches(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminDisableRedeemBatch(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := service.AdminDisableRedeemBatch(actor, id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]bool{"disabled": true})
}

func RedeemCode(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	ip := r.Header.Get("X-Forwarded-For")
	if ip == "" {
		ip = strings.Split(r.RemoteAddr, ":")[0]
	}
	result, err := service.RedeemCode(actor, req.Code, ip)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
