package handler

import (
	"net/http"
	"time"

	"mfncanvas/internal/repository"
)

func AdminSmsLogs(w http.ResponseWriter, r *http.Request) {
	items, total, err := repository.ListSmsSendRecords(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"items": items, "total": total})
}

func AdminSmsStats(w http.ResponseWriter, r *http.Request) {
	day := r.URL.Query().Get("date")
	if day == "" {
		day = time.Now().Format("2006-01-02")
	}
	stats, err := repository.SmsSendStats(day)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, stats)
}

func AdminLoginLogs(w http.ResponseWriter, r *http.Request) {
	items, total, err := repository.ListLoginLogs(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"items": items, "total": total})
}

func AdminRiskEvents(w http.ResponseWriter, r *http.Request) {
	items, total, err := repository.ListRiskEvents(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"items": items, "total": total})
}