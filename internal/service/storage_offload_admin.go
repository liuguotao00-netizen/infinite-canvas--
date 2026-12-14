package service

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// AdminListOffloadJobs 管理端分页查询补传队列。
func AdminListOffloadJobs(actor model.AuthUser, query model.Query) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	query.Normalize()
	items, total, err := repository.ListStorageOffloadJobs(query)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.StorageOffloadJob{}
	}
	_ = AppendAdminAudit(actor.ID, "storage_offload.list", "storage_offload_job", "", "查看补传队列", map[string]any{
		"status": query.Status, "page": query.Page, "pageSize": query.PageSize,
	})
	return map[string]any{"items": items, "total": total}, nil
}

// AdminCancelOffloadJob 管理端取消等待中的补传任务。
func AdminCancelOffloadJob(actor model.AuthUser, id string) (*model.StorageOffloadJob, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	job, err := repository.CancelStorageOffloadJob(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	_ = AppendAdminAudit(actor.ID, "storage_offload.cancel", "storage_offload_job", job.ID, "取消补传任务", map[string]any{
		"userId": job.UserID, "objectId": job.ObjectID, "status": job.Status,
	})
	return job, nil
}
