package service

import (
	"context"
	"errors"
	"sort"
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
			ID: row.ID, Provider: provider,
			Endpoint: row.Endpoint, Bucket: row.Bucket, ObjectKey: row.ObjectKey,
			Kind: row.Kind, Status: string(row.Status), FileURL: ResourceFileURL(row.ID),
			MimeType: row.MimeType, Bytes: row.Size,
			Width: row.Width, Height: row.Height, DurationMs: row.DurationMs,
			UserID: row.UserID, UserName: userName, CreatedAt: row.CreatedAt,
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

// AdminDeleteStorageObjects 按归属账号分组、依统一锁顺序（配额锁 → owner 锁 → FOR UPDATE 资源行锁）
// 在单事务内复查 resource_references，仅对确认零引用的资源软删并投递物理删除 outbox，彻底消除 TOCTOU；
// 提交后失效受影响账号的本机及全集群用量缓存，并在事务外异步排空物理删除任务。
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
	if len(unique) == 0 {
		return AdminDeleteStorageResult{Deleted: []string{}, Blocked: []AdminDeleteStorageBlockedItem{}}, nil
	}
	initialByID, getErr := storagerepository.NewStore(svc.store).GetResourcesByIDs(unique)
	if getErr != nil {
		return AdminDeleteStorageResult{}, getErr
	}
	deletedSet := make(map[string]bool, len(unique))
	blockedByID := make(map[string]AdminDeleteStorageBlockedItem)
	ownerGroups := make(map[string][]string)
	for _, id := range unique {
		res, exists := initialByID[id]
		if !exists {
			deletedSet[id] = true
			continue
		}
		ownerKey := strings.TrimSpace(res.UserID)
		ownerGroups[ownerKey] = append(ownerGroups[ownerKey], id)
	}
	ownerKeys := make([]string, 0, len(ownerGroups))
	for ownerKey := range ownerGroups {
		ownerKeys = append(ownerKeys, ownerKey)
	}
	sort.Strings(ownerKeys)

	totalJobs := 0
	invalidatedUsers := make([]string, 0, len(ownerKeys))
	invalidateAll := false
	for _, ownerKey := range ownerKeys {
		groupIDs := ownerGroups[ownerKey]
		quotaKey := ownerKey
		if quotaKey == "" {
			quotaKey = "__admin__"
		}
		var (
			groupDeleted []string
			groupBlocked []AdminDeleteStorageBlockedItem
			groupJobs    int
		)
		err := svc.runtime().WithQuota(quotaKey, func() error {
			return svc.store.Transaction(func(tx *gorm.DB) error {
				if ownerKey != "" {
					if lockErr := storagerepository.LockResourceOwnerTx(tx, ownerKey); lockErr != nil {
						return lockErr
					}
				}
				storeTx := storagerepository.NewStore(tx)
				lockedByID, lockErr := storeTx.LockResourcesByIDsForUpdateTx(tx, groupIDs)
				if lockErr != nil {
					return lockErr
				}
				existingIDs := make([]string, 0, len(groupIDs))
				for _, id := range groupIDs {
					if _, exists := lockedByID[id]; !exists {
						groupDeleted = append(groupDeleted, id)
						continue
					}
					existingIDs = append(existingIDs, id)
				}
				if len(existingIDs) == 0 {
					return nil
				}
				blockedMap, blockErr := svc.blockedStorageResources(tx, existingIDs)
				if blockErr != nil {
					for _, id := range existingIDs {
						groupBlocked = append(groupBlocked, AdminDeleteStorageBlockedItem{
							ID: id, Reason: blockErr.Error(), References: []storagedto.StorageObjectRef{},
						})
					}
					return nil
				}
				blockedIDs := make([]string, 0, len(blockedMap))
				for _, id := range existingIDs {
					if blockedMap[id] {
						blockedIDs = append(blockedIDs, id)
					}
				}
				var refsByID map[string][]storagedto.StorageObjectRef
				if len(blockedIDs) > 0 {
					var refErr error
					refsByID, refErr = svc.listStorageReferencesBatch(tx, blockedIDs)
					if refErr != nil {
						refsByID = map[string][]storagedto.StorageObjectRef{}
					}
				}
				toDelete := make([]storagedto.Resource, 0, len(existingIDs))
				for _, id := range existingIDs {
					if blockedMap[id] {
						refs := refsByID[id]
						if refs == nil {
							refs = []storagedto.StorageObjectRef{}
						}
						groupBlocked = append(groupBlocked, AdminDeleteStorageBlockedItem{
							ID: id, Reason: "资源仍被引用，无法删除", References: refs,
						})
						continue
					}
					toDelete = append(toDelete, lockedByID[id])
				}
				if len(toDelete) == 0 {
					return nil
				}
				jobs, jobErr := svc.buildResourceDeletionJobsWithDB(tx, toDelete)
				if jobErr != nil {
					return jobErr
				}
				if delErr := storeTx.SoftDeleteResourcesWithJobsTx(tx, toDelete, jobs); delErr != nil {
					if errors.Is(delErr, gorm.ErrRecordNotFound) {
						return nil
					}
					return delErr
				}
				for _, resource := range toDelete {
					groupDeleted = append(groupDeleted, resource.ID)
				}
				groupJobs = len(jobs)
				return nil
			})
		})
		if err != nil {
			return AdminDeleteStorageResult{}, err
		}
		for _, id := range groupDeleted {
			deletedSet[id] = true
		}
		for _, item := range groupBlocked {
			blockedByID[item.ID] = item
		}
		if len(groupDeleted) > 0 {
			if ownerKey != "" {
				invalidatedUsers = append(invalidatedUsers, ownerKey)
			} else {
				invalidateAll = true
			}
		}
		totalJobs += groupJobs
	}

	if invalidateAll {
		svc.runtime().InvalidateAll()
	} else {
		for _, userID := range invalidatedUsers {
			svc.runtime().Invalidate(userID)
		}
	}
	if len(invalidatedUsers) > 0 || invalidateAll {
		svc.RefreshStorageJobBacklog()
	}
	if totalJobs > 0 {
		count := totalJobs
		svc.runAsync(func(parent context.Context) {
			// 后台物理删除由回调异步执行：使用 2 分钟有界上下文，并继承关停取消信号。
			ctx, cancel := context.WithTimeout(kernel.EnsureContext(parent), 2*time.Minute)
			defer cancel()
			svc.drainResourceDeletionJobsContext(ctx, count)
		})
	}
	deleted := make([]string, 0, len(deletedSet))
	blocked := make([]AdminDeleteStorageBlockedItem, 0, len(blockedByID))
	for _, id := range unique {
		if deletedSet[id] {
			deleted = append(deleted, id)
		}
		if item, isBlocked := blockedByID[id]; isBlocked {
			blocked = append(blocked, item)
		}
	}
	return AdminDeleteStorageResult{Deleted: deleted, Blocked: blocked}, nil
}
