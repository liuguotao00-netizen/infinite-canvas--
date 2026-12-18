package handler

import (
	"net/http"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

func AdminSmsLogs(w http.ResponseWriter, r *http.Request) {
	items, total, err := service.ListAdminSmsLogs(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, itemsTotalResponse[model.SmsSendRecord]{Items: items, Total: total})
}

func AdminSmsStats(w http.ResponseWriter, r *http.Request) {
	stats, err := service.AdminSmsStats(r.URL.Query().Get("date"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, stats)
}

func AdminLoginLogs(w http.ResponseWriter, r *http.Request) {
	items, total, err := service.ListAdminLoginLogs(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, itemsTotalResponse[model.LoginLog]{Items: items, Total: total})
}

func AdminRiskEvents(w http.ResponseWriter, r *http.Request) {
	items, total, err := service.ListAdminRiskEvents(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, itemsTotalResponse[model.RiskEvent]{Items: items, Total: total})
}
