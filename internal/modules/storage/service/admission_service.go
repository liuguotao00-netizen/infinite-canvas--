package service

import (
	"strings"
	"time"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdmitMediaTaskCreate 媒体任务创建预检：只读、文件头寸、日上传余量、素材条数、TaskCount/TaskBytes。
func (svc Service) AdmitMediaTaskCreate(userID string, estimatedTaskBytes int64) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	return svc.runtime().WithQuota(userID, func() error {
		if err := svc.requireStorageWritable(userID); err != nil {
			return err
		}
		runtimePolicy, err := svc.runtimePolicy()
		if err != nil {
			return err
		}
		policy := runtimePolicy.Resource
		now := time.Now().UTC()
		total, _, _, _, err := EffectiveFileQuotaBytes(svc.store, userID, policyFileQuotaBytes(policy), now)
		if err != nil {
			return err
		}
		used, err := storagerepository.NewStore(svc.store).SumStorageBytesByUser(userID)
		if err != nil {
			return err
		}
		if used >= total {
			return StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "账号文件容量不足，无法创建任务")
		}
		day := now.Format("2006-01-02")
		dailyUsed, err := storagerepository.NewStore(svc.store).GetDailyUploadBytes(userID, day)
		if err != nil {
			return err
		}
		if dailyUsed+storageMegabytes(policy.GeneratedFileMB) > storageMegabytes(policy.DailyUploadMB) {
			return StorageCapacityError(kernel.ReasonDailyUploadExceeded, "今日上传额度不足以容纳生成结果")
		}
		if svc.deps.Admission == nil {
			return nil
		}
		if policy.AssetCount > 0 {
			count, err := svc.deps.Admission.AssetCount(userID)
			if err != nil {
				return err
			}
			if count >= policy.AssetCount {
				return StorageCapacityError(kernel.ReasonAssetCountExceeded, "素材数量已达上限")
			}
		}
		if policy.TaskCount > 0 {
			count, err := svc.deps.Admission.TaskCount(userID)
			if err != nil {
				return err
			}
			if count >= policy.TaskCount {
				return StorageCapacityError(kernel.ReasonTaskCountExceeded, "任务数量已达上限")
			}
		}
		usedTask, err := svc.deps.Admission.TaskBytes(userID)
		if err != nil {
			return err
		}
		delta := estimatedTaskBytes
		if delta <= 0 {
			delta = 4096
		}
		if usedTask+delta > storageGigabytes(policy.TaskDataGB) {
			return StorageCapacityError(kernel.ReasonTaskDataExceeded, "任务数据容量不足")
		}
		return nil
	})
}
