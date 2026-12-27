package service

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	gorm "gorm.io/gorm"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
)

const uploadSessionCleanupInterval = 10 * time.Minute

// UploadTempRetention 是普通上传临时文件的最长保留时间；超过后视为进程崩溃残留。
const UploadTempRetention = 2 * time.Hour

// RunUploadSessionCleanupWorkerContext 使用注入依赖的 Service 定期清理过期上传会话与云端未完成 Multipart 碎片。
// ctx 取消后立即退出，不阻塞进程优雅关停。
func (svc Service) RunUploadSessionCleanupWorkerContext(ctx context.Context) error {
	svc.CleanupExpiredUploadSessionsContext(ctx, time.Now().UTC())
	ticker := time.NewTicker(uploadSessionCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			svc.CleanupExpiredUploadSessionsContext(ctx, time.Now().UTC())
		}
	}
}

// CleanupExpiredUploadSessionsContext 使用当前 Service 的出站连接池与策略中止过期云端分片会话并清理预留记录。
func (svc Service) CleanupExpiredUploadSessionsContext(ctx context.Context, now time.Time) {
	cleanupExpiredUploadSessions(ctx, svc.store, &svc, now)
}

func cleanupExpiredUploadSessions(ctx context.Context, store *gorm.DB, svc *Service, now time.Time) {
	// 本机临时目录（普通上传中转、生成暂存、流式媒体临时文件）归属各实例本地磁盘，必须每台实例独立清理。
	CleanupStaleUploadTempFiles(now)
	CleanupStaleMediaStagingFiles(now)
	CleanupStaleMediaStreamFiles(now)
	// 数据库过期预留扫描与云端 Multipart 中止通过 PG 咨询锁跨实例互斥，避免多副本重复中止同一云端分片会话。
	if store != nil {
		if _, lockErr := database.TryWithAdvisoryLock(ctx, store, "upload-session-cleanup", func(lockCtx context.Context) error {
			cleanupExpiredUploadReservationsLocked(lockCtx, store, svc, now)
			return nil
		}); lockErr != nil && ctx.Err() == nil {
			slog.Warn("upload session cleanup advisory lock failed", "err", lockErr)
		}
	}
	cleanupOrphanUploadChunkDirs(store, now)
}

func cleanupExpiredUploadReservationsLocked(ctx context.Context, store *gorm.DB, svc *Service, now time.Time) {
	repo := storagerepository.NewStore(store)
	rows, err := repo.ListExpiredUploadReservations(now)
	if err != nil {
		slog.Warn(fmt.Sprintf("list expired upload reservations failed err=%v", err))
		return
	}
	deletableIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if !abortExpiredCloudUploadReservation(ctx, svc, row) {
			slog.Warn("abort expired cloud multipart upload failed; retaining reservation for retry", "upload_id", row.ID, "object_key", row.ObjectKey)
			continue
		}
		deletableIDs = append(deletableIDs, row.ID)
	}
	if len(deletableIDs) > 0 {
		if err := repo.DeleteUploadReservationsByIDs(deletableIDs); err != nil {
			slog.Warn(fmt.Sprintf("delete expired upload reservations failed err=%v", err))
			return
		}
		for _, id := range deletableIDs {
			if ValidUploadID(id) {
				_ = os.RemoveAll(ChunkUploadDir(id))
			}
		}
	}
}

func cleanupOrphanUploadChunkDirs(store *gorm.DB, now time.Time) {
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
	cleanupStaleFilesInDir(config.DataPath("media-staging"), "media staging", now)
}

// CleanupStaleMediaStreamFiles 清理流式媒体中转目录（DATA_DIR/tmp/media-stream）中进程异常退出遗留的过期临时文件。
func CleanupStaleMediaStreamFiles(now time.Time) {
	cleanupStaleFilesInDir(MediaStreamTempDir(), "media stream", now)
}

func cleanupStaleFilesInDir(root, label string, now time.Time) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn(fmt.Sprintf("scan %s failed err=%v", label, err))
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
