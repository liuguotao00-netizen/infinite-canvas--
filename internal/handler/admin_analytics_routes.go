package handler

import (
	"mfncanvas/internal/service/analytics"
	"net/http"
	"time"

	"mfncanvas/internal/service"
)

func AdminAnalyticsOverview(w http.ResponseWriter, r *http.Request, analyticsQuery analytics.Query) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	overview, err := analytics.AdminAnalytics(actor, analyticsQuery)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, overview)
}

func AdminAnalyticsCSV(w http.ResponseWriter, r *http.Request, analyticsQuery analytics.Query) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	data, err := analytics.AdminAnalyticsCSV(actor, analyticsQuery)
	if err != nil {
		FailError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=analytics-"+time.Now().UTC().Format("20060102-150405")+".csv")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	_, _ = w.Write(data)
}
