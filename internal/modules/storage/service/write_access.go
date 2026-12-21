package service

import (
	storageMod "mfncanvas/internal/modules/storage"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"
)

// WriteAccess 与后台任务共用用量缓存，读取失败时禁止放行写请求。
type WriteAccess func(string) (storageMod.AccountFileStorageUsage, error)

func (load WriteAccess) RequireStorageWritable(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	if load == nil {
		return nil
	}
	usage, err := load(userID)
	if err != nil {
		return err
	}
	return RequireStorageUsageWritable(usage)
}

// RequireStorageUsageWritable 按用量快照判定只读写准入；读取失败由调用方显式返回。
func RequireStorageUsageWritable(usage storageMod.AccountFileStorageUsage) error {
	if !usage.ReadOnly {
		return nil
	}
	msg := "账号文件已超出容量且宽限期已结束，当前为只读状态。请删除素材腾出空间或购买存储空间"
	details := map[string]any{"usedBytes": usage.UsedBytes, "totalBytes": usage.TotalBytes}
	if usage.ReadOnlyAt != nil {
		details["readOnlyAt"] = usage.ReadOnlyAt
	}
	return kernel.StorageReadOnly(msg, details)
}
