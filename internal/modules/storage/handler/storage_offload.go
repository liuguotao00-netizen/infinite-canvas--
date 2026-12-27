package storage

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// AdminListOffloadJobs 分页列出补传队列。
func (endpoints Endpoints) AdminListOffloadJobs(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.StorageOffloadUseCases.AdminListOffloadJobs(actor.Actor(), httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminCancelOffloadJob 取消等待中的补传任务。
func (endpoints Endpoints) AdminCancelOffloadJob(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	job, err := endpoints.StorageOffloadUseCases.AdminCancelOffloadJob(actor.Actor(), id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, job)
}
