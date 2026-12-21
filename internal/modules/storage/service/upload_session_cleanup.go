package service

import (
	"context"
	"fmt"
	"log/slog"

	gorm "gorm.io/gorm"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"os"
	"path/filepath"
	"time"
)

const uploadSessionCleanupInterval = 10 * time.Minute

// UploadTempRetention 是普通上传临时文件的最长保留时间；超过后视为进程崩溃残留。
const UploadTempRetention = 2 * time.Hour

// RunUploadSessionCleanupWorker 定期清理过期/已完成的上传预留与分片目录，并回收无主残留目录。
// ctx 取消后立即退出，不阻塞进程优雅关停。
func RunUploadSessionCleanupWorker(store *gorm.DB, ctx context.Context) error {
	CleanupExpiredUploadSessions(store, time.Now().UTC())
	ticker := time.NewTicker(uploadSessionCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			CleanupExpiredUploadSessions(store, time.Now().UTC())
		}
	}
}

// CleanupExpiredUploadSessions 删除已消费/过期的 upload_reservations 行并同步清理对应 chunk 目录。
func CleanupExpiredUploadSessions(store *gorm.DB, now time.Time) {
	CleanupStaleUploadTempFiles(now)
	CleanupStaleMediaStagingFiles(now)
	ids, err := storagerepository.NewStore(store).DeleteExpiredUploadReservations(now)
	if err != nil {
		slog.Warn(fmt.Sprintf("cleanup expired upload reservations failed err=%v", err))
		return
	}
	for _, id := range ids {
		if ValidUploadID(id) {
			_ = os.RemoveAll(ChunkUploadDir(id))
		}
	}
	active, err := storagerepository.NewStore(store).ListActiveUploadReservationIDs(now)
	if err != nil {
		slog.Warn(fmt.Sprintf("list active upload reservations failed err=%v", err))
		return
	}
	root := config.DataPath("upload-chunks")
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn(fmt.Sprintf("scan upload chunks failed err=%v", err))
		}
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !ValidUploadID(entry.Name()) {
			continue
		}
		if _, ok := active[entry.Name()]; ok {
			continue
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) < UploadReservationTTL {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, entry.Name()))
	}
}

// CleanupStaleUploadTempFiles 清理普通上传在 DATA_DIR/upload-tmp 下遗留的过期中转文件。
func CleanupStaleUploadTempFiles(now time.Time) {
	root := config.DataPath("upload-tmp")
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn(fmt.Sprintf("scan upload temp failed err=%v", err))
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) < UploadTempRetention {
			continue
		}
		_ = os.Remove(filepath.Join(root, entry.Name()))
	}
}

// CleanupStaleMediaStagingFiles 清理生成媒体暂存目录（DATA_DIR/media-staging）中进程崩溃遗留的过期文件。
func CleanupStaleMediaStagingFiles(now time.Time) {
	root := config.DataPath("media-staging")
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn(fmt.Sprintf("scan media staging failed err=%v", err))
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) < UploadTempRetention {
			continue
		}
		_ = os.Remove(filepath.Join(root, entry.Name()))
	}
}
