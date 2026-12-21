package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminListStorageObjects 管理端分页列出资源（resources 表）。
func (svc Service) AdminListStorageObjects(query kernel.Query) (AdminStorageObjectList, error) {
	if raw := strings.TrimSpace(query.UserID); raw != "" {
		if svc.deps.Users == nil {
			return AdminStorageObjectList{}, errors.New("用户查询端口未配置")
		}
		ids := []string{}
		if user, ok, err := svc.deps.Users.UserByID(raw); err != nil {
			return AdminStorageObjectList{}, err
		} else if ok {
			ids = []string{user.ID}
		} else {
			matched, err := svc.deps.Users.UserIDsByKeyword(raw)
			if err != nil {
				return AdminStorageObjectList{}, err
			}
			ids = matched
		}
		if len(ids) == 0 {
			return AdminStorageObjectList{Items: []AdminStorageObjectItem{}, Total: 0, Bytes: 0}, nil
		}
		if len(ids) == 1 && ids[0] == raw {
			query.UserID = ids[0]
			query.UserIDs = nil
		} else {
			query.UserID = ""
			query.UserIDs = ids
		}
	}
	rows, total, err := storagerepository.NewStore(svc.store).ListResources(query)
	if err != nil {
		return AdminStorageObjectList{}, err
	}
	userIDs := make([]string, 0, len(rows))
	seenUsers := map[string]bool{}
	for _, row := range rows {
		if row.UserID == "" || seenUsers[row.UserID] {
			continue
		}
		seenUsers[row.UserID] = true
		userIDs = append(userIDs, row.UserID)
	}
	users := map[string]UserInfo{}
	if svc.deps.Users != nil && len(userIDs) > 0 {
		loaded, err := svc.deps.Users.UsersByIDs(userIDs)
		if err != nil {
			return AdminStorageObjectList{}, err
		}
		users = loaded
	}
	sumUserID := query.UserID
	if sumUserID == "" && len(query.UserIDs) == 1 {
		sumUserID = query.UserIDs[0]
	}
	bytes, err := storagerepository.NewStore(svc.store).SumResourceBytesByUser(sumUserID)
	if err != nil {
		return AdminStorageObjectList{}, err
	}
	items := make([]AdminStorageObjectItem, 0, len(rows))
	for _, row := range rows {
		provider := row.Provider
		if strings.TrimSpace(provider) == "" {
			provider = "local"
		}
		userName := row.UserID
		if user, ok := users[row.UserID]; ok {
			userName = adminResourceDisplayName(user)
		}
		items = append(items, AdminStorageObjectItem{
			ID: row.ID, ProviderID: provider, Provider: provider, Vendor: provider,
			Endpoint: row.Endpoint, Bucket: row.Bucket, ObjectKey: row.ObjectKey,
			Kind: row.Kind, Status: string(row.Status), FileURL: ResourceFileURL(row.ID),
			MimeType: row.MimeType, Bytes: row.Size, Size: row.Size,
			Width: row.Width, Height: row.Height, DurationMs: row.DurationMs,
			CreatedBy: row.UserID, UserID: row.UserID, UserName: userName, CreatedAt: row.CreatedAt,
		})
	}
	return AdminStorageObjectList{Items: items, Total: total, Bytes: bytes}, nil
}

func adminResourceDisplayName(user UserInfo) string {
	if name := strings.TrimSpace(user.Username); name != "" {
		return name
	}
	return user.ID
}

// AdminDeleteStorageObjects 批量删除管理端资源：业务引用阻断、硬删行 + 物理 outbox。
func (svc Service) AdminDeleteStorageObjects(ids []string) (AdminDeleteStorageResult, error) {
	unique := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) > AdminResourceDeleteBatchLimit {
		return AdminDeleteStorageResult{}, errors.New("单次最多删除 100 条资源")
	}
	var result AdminDeleteStorageResult
	err := svc.runtime().WithQuota("__admin__", func() error {
		deleted := []string{}
		blocked := []AdminDeleteStorageBlockedItem{}
		toDelete := make([]storagedto.Resource, 0, len(unique))
		for _, id := range unique {
			resource, getErr := storagerepository.NewStore(svc.store).GetResource(id)
			if getErr != nil {
				if errors.Is(getErr, gorm.ErrRecordNotFound) {
					deleted = append(deleted, id)
					continue
				}
				blocked = append(blocked, AdminDeleteStorageBlockedItem{ID: id, Reason: getErr.Error(), References: []storagedto.StorageObjectRef{}})
				continue
			}
			refs, refErr := svc.listStorageReferences(id)
			if refErr != nil {
				blocked = append(blocked, AdminDeleteStorageBlockedItem{ID: id, Reason: refErr.Error(), References: []storagedto.StorageObjectRef{}})
				continue
			}
			if len(refs) > 0 {
				if refs == nil {
					refs = []storagedto.StorageObjectRef{}
				}
				blocked = append(blocked, AdminDeleteStorageBlockedItem{
					ID: id, Reason: "资源仍被引用，无法删除", References: refs,
				})
				continue
			}
			toDelete = append(toDelete, resource)
		}
		if len(toDelete) > 0 {
			jobs, jobErr := svc.buildResourceDeletionJobs(toDelete)
			if jobErr != nil {
				return jobErr
			}
			if delErr := storagerepository.NewStore(svc.store).SoftDeleteResourcesWithJobs(toDelete, jobs); delErr != nil {
				return delErr
			}
			for _, resource := range toDelete {
				deleted = append(deleted, resource.ID)
			}
			if len(jobs) > 0 {
				count := len(jobs)
				svc.runAsync(func(parent context.Context) {
					// 后台物理删除由回调异步执行：使用 2 分钟有界上下文，并继承关停取消信号。
					ctx, cancel := context.WithTimeout(kernel.EnsureContext(parent), 2*time.Minute)
					defer cancel()
					svc.drainResourceDeletionJobsContext(ctx, count)
				})
			}
		}
		result = AdminDeleteStorageResult{Deleted: deleted, Blocked: blocked}
		return nil
	})
	if err != nil {
		return AdminDeleteStorageResult{}, err
	}
	return result, nil
}
