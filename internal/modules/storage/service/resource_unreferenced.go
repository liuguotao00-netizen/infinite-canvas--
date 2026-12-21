package service

import (
	"context"
	"errors"
	"strings"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"

	"gorm.io/gorm"
)

// ResourceReleaseOutcome 是系统回收无引用资源的结果。
type ResourceReleaseOutcome string

const (
	// ResourceReleaseDeleted 已软删资源并写入删除 outbox。
	ResourceReleaseDeleted ResourceReleaseOutcome = "deleted"
	// ResourceReleaseRetained 仍被业务引用，保留对象。
	ResourceReleaseRetained ResourceReleaseOutcome = "retained"
	// ResourceReleaseMissing 资源不存在或已删除，视为幂等完成。
	ResourceReleaseMissing ResourceReleaseOutcome = "missing"
)

// ReleaseUnreferencedResource 在确认无业务引用后软删资源并写入 resource_deletion_jobs。
// 引用查询失败返回错误且不删除；仍被引用返回 retained；不在本方法内调用云 SDK。
func (svc Service) ReleaseUnreferencedResource(ctx context.Context, userID, resourceID string) (ResourceReleaseOutcome, error) {
	_ = ctx
	resourceID = strings.TrimSpace(resourceID)
	userID = strings.TrimSpace(userID)
	if resourceID == "" {
		return ResourceReleaseMissing, nil
	}
	resource, err := storagerepository.NewStore(svc.store).GetResource(resourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ResourceReleaseMissing, nil
		}
		return "", err
	}
	if userID != "" && strings.TrimSpace(resource.UserID) != "" && resource.UserID != userID {
		return "", errors.New("无权回收该资源")
	}
	refs, refErr := svc.listStorageReferences(resourceID)
	if refErr != nil {
		return "", refErr
	}
	if len(refs) > 0 {
		return ResourceReleaseRetained, nil
	}
	jobs, jobErr := svc.buildResourceDeletionJobs([]storagedto.Resource{resource})
	if jobErr != nil {
		return "", jobErr
	}
	if err := storagerepository.NewStore(svc.store).SoftDeleteResourcesWithJobs([]storagedto.Resource{resource}, jobs); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ResourceReleaseMissing, nil
		}
		return "", err
	}
	svc.RefreshStorageJobBacklog()
	return ResourceReleaseDeleted, nil
}
