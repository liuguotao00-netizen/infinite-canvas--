package handler

import (
	"net/http"

	"mfncanvas/internal/service"
)

// AdminListOffloadJobs 分页列出补传队列。
func AdminListOffloadJobs(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminListOffloadJobs(actor, parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

// AdminCancelOffloadJob 取消等待中的补传任务。
func AdminCancelOffloadJob(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	job, err := service.AdminCancelOffloadJob(actor, id)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, job)
}
