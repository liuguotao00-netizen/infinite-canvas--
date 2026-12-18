package service

import (
	"mfncanvas/internal/service/audit"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// AdminOffloadJobList 补传队列分页结果。
type AdminOffloadJobList struct {
	Items []model.ResourceOffloadJob `json:"items"`
	Total int64                      `json:"total"`
}

// AdminListOffloadJobs 管理端分页查询补传队列。
func AdminListOffloadJobs(actor model.AuthUser, query model.Query) (AdminOffloadJobList, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminOffloadJobList{}, err
	}
	query.Normalize()
	items, total, err := repository.ListResourceOffloadJobs(query)
	if err != nil {
		return AdminOffloadJobList{}, err
	}
	if items == nil {
		items = []model.ResourceOffloadJob{}
	}
	_ = audit.AppendAdminAudit(actor.ID, "storage_offload.list", "resource_offload_job", "", "查看补传队列", map[string]any{
		"status": query.Status, "page": query.Page, "pageSize": query.PageSize,
	})
	return AdminOffloadJobList{Items: items, Total: total}, nil
}

// AdminCancelOffloadJob 管理端取消等待中的补传任务。
func AdminCancelOffloadJob(actor model.AuthUser, id string) (*model.ResourceOffloadJob, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	job, err := repository.CancelResourceOffloadJob(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "storage_offload.cancel", "resource_offload_job", job.ID, "取消补传任务", map[string]any{
		"userId": job.UserID, "resourceId": job.ResourceID, "status": job.Status,
	})
	return job, nil
}
