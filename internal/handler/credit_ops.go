package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"mfncanvas/internal/service"
)

func GetWallet(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	summary, err := service.GetUserWallet(user.ID, parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, summary)
}

func WalletCheckin(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	result, err := service.CheckinCredits(user)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminBillingOrders(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := service.ListAdminBillingOrders(r.URL.Query().Get("status"), r.URL.Query().Get("keyword"), page, pageSize)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminResolveBillingOrder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	var body struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if err := service.ResolveBillingOrder(actor.ID, id, body.Action, body.Note); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AdminBatchResolveBillingOrders(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, service.MsgLoginRequired)
		return
	}
	var body struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
		Note   string   `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.ResolveBillingOrders(actor.ID, body.IDs, body.Action, body.Note)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
