package service

import (
	"strings"
	"time"

	"mfncanvas/internal/repository"
)

// AdmitMediaTaskCreate 媒体任务创建预检：只读、文件头寸、日上传余量、素材条数、TaskCount/TaskBytes。
func AdmitMediaTaskCreate(userID string, estimatedTaskBytes int64) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	return withStorageQuota(userID, func() error {
		if err := RequireStorageWritable(userID); err != nil {
			return err
		}
		policy := requireRuntimePolicy()
		total, _, _, _, err := EffectiveFileQuotaBytes(userID, policyFileQuotaBytes(policy.Resource), timeNowUTC())
		if err != nil {
			return err
		}
		used, err := repository.SumStorageBytesByUser(userID)
		if err != nil {
			return err
		}
		if used >= total {
			return storageCapacityError{message: "账号文件容量不足，无法创建任务", code: "storage_capacity_exceeded"}
		}
		day := timeNowUTC().Format("2006-01-02")
		dailyUsed, err := repository.GetDailyUploadBytes(userID, day)
		if err != nil {
			return err
		}
		if dailyUsed+megabytes(policy.Resource.GeneratedFileMB) > megabytes(policy.Resource.DailyUploadMB) {
			return storageCapacityError{message: "今日上传额度不足以容纳生成结果", code: "daily_upload_exceeded"}
		}
		if policy.Resource.AssetCount > 0 {
			count, err := repository.CountAssets(userID)
			if err != nil {
				return err
			}
			if count >= policy.Resource.AssetCount {
				return storageCapacityError{message: "素材数量已达上限", code: "asset_count_exceeded"}
			}
		}
		if policy.Resource.TaskCount > 0 {
			count, err := repository.CountUserTasks(userID)
			if err != nil {
				return err
			}
			if count >= policy.Resource.TaskCount {
				return storageCapacityError{message: "任务数量已达上限", code: "task_count_exceeded"}
			}
		}
		usedTask, err := repository.SumUserTaskBytes(userID)
		if err != nil {
			return err
		}
		delta := estimatedTaskBytes
		if delta <= 0 {
			delta = 4096
		}
		if usedTask+delta > gigabytes(policy.Resource.TaskDataGB) {
			return storageCapacityError{message: "任务数据容量不足", code: "task_data_exceeded"}
		}
		return nil
	})
}

func timeNowUTC() time.Time {
	return time.Now().UTC()
}
