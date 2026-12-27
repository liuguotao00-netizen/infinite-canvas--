package service

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdmitMediaTaskCreate 媒体任务创建预检（独立入口）：内部先获取账号级存储配额锁。
// 联合写入（建单）必须在开启数据库事务前由最外层调用 WithQuota，并改用 AdmitMediaTaskCreateInTx。
func (svc Service) AdmitMediaTaskCreate(userID string, estimatedTaskBytes int64) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	return svc.runtime().WithQuota(userID, func() error {
		return svc.admitMediaTaskCreateLocked(svc.store, userID, estimatedTaskBytes)
	})
}

// AdmitMediaTaskCreateInTx 在调用方数据库事务内执行媒体任务创建预检：
//   - 只读、文件头寸、日上传余量、素材条数、TaskCount/TaskBytes；
//   - 调用方必须在开启事务前已持有账号存储配额锁（WithQuota），本函数不获取进程内配额锁，
//     避免在数据库事务内反向等待配额锁导致与画布/素材写入交叉死锁。
func (svc Service) AdmitMediaTaskCreateInTx(store *gorm.DB, userID string, estimatedTaskBytes int64) error {
	if store == nil {
		return errors.New("媒体任务准入预检缺少事务连接")
	}
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	return svc.admitMediaTaskCreateLocked(store, userID, estimatedTaskBytes)
}

func (svc Service) admitMediaTaskCreateLocked(store *gorm.DB, userID string, estimatedTaskBytes int64) error {
	if err := svc.RequireStorageWritableInTx(store, userID); err != nil {
		return err
	}
	runtimePolicy, err := svc.runtimePolicyInTx(store)
	if err != nil {
		return err
	}
	policy := runtimePolicy.Resource
	now := time.Now().UTC()
	total, _, _, _, err := EffectiveFileQuotaBytes(store, userID, policyFileQuotaBytes(policy), now)
	if err != nil {
		return err
	}
	used, err := storagerepository.NewStore(store).SumStorageBytesByUser(userID)
	if err != nil {
		return err
	}
	if used >= total {
		return StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "账号文件容量不足，无法创建任务")
	}
	day := now.Format("2006-01-02")
	dailyUsed, err := storagerepository.NewStore(store).GetDailyUploadBytes(userID, day)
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
		count, err := svc.deps.Admission.AssetCount(store, userID)
		if err != nil {
			return err
		}
		if count >= policy.AssetCount {
			return StorageCapacityError(kernel.ReasonAssetCountExceeded, "素材数量已达上限")
		}
	}
	if policy.TaskCount > 0 {
		count, err := svc.deps.Admission.TaskCount(store, userID)
		if err != nil {
			return err
		}
		if count >= policy.TaskCount {
			return StorageCapacityError(kernel.ReasonTaskCountExceeded, "任务数量已达上限")
		}
	}
	usedTask, err := svc.deps.Admission.TaskBytes(store, userID)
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
}
