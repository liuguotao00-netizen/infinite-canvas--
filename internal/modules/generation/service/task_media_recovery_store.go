package service

import (
	storagesvc "mfncanvas/internal/modules/storage/service"

	gorm "gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"

	generationdto "mfncanvas/internal/modules/generation/dto"

	"os"
	"path/filepath"
	"strings"
)

// mediaCheckpoint 只保存可重新下载的上游地址，不暂存文件正文。
func SaveMediaCheckpoint(store *gorm.DB, task *generationdto.Task, checkpoint *mediaCheckpoint, stage string) error {
	encoded, err := EncodeMediaCheckpoint(checkpoint)
	if err != nil {
		return err
	}
	return generationrepository.NewStore(store).SaveTaskMediaCheckpoint(task, encoded, stage)
}

func mediaStagingDir() string {
	return filepath.Join(filepath.Dir(storagesvc.LocalStorageDataDir()), "media-staging")
}

func mediaTempPath(name string) string {
	name = strings.TrimSpace(name)
	if !strings.HasPrefix(name, "result-") || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) {
		return ""
	}
	return filepath.Join(mediaStagingDir(), name)
}

func RemoveStagedMedia(name string) {
	if path := mediaTempPath(name); path != "" {
		_ = os.Remove(path)
	}
}

func readStagedOrStoredMedia(item mediaCheckpointItem) ([]byte, string, bool) {
	if id := strings.TrimSpace(item.ResourceID); id != "" {
		if path, err := storagesvc.LocalObjectPath(id); err == nil {
			if data, readErr := os.ReadFile(path); readErr == nil && len(data) > 0 && len(data) <= MaxProtocolResponseBytes {
				return data, id, true
			}
		}
	}
	if path := mediaTempPath(item.TempName); path != "" {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 && len(data) <= MaxProtocolResponseBytes {
			return data, item.ResourceID, true
		}
	}
	return nil, "", false
}

// MediaPayloadFromCheckpoint 读取失败任务检查点里已暂存/落盘的媒体字节，避免重复下载。
func MediaPayloadFromCheckpoint(task *generationdto.Task, rawURL string) ([]byte, string, bool) {
	if task == nil || strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, "", false
	}
	checkpoint, err := DecodeMediaCheckpoint(task)
	if err != nil {
		return nil, "", false
	}
	rawURL = strings.TrimSpace(rawURL)
	for _, item := range checkpoint.Items {
		if strings.TrimSpace(item.Reference.URL) != rawURL {
			continue
		}
		data, _, ok := readStagedOrStoredMedia(item)
		if !ok {
			return nil, "", false
		}
		mimeType := strings.TrimSpace(item.Reference.MIMEType)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		return data, mimeType, true
	}
	return nil, "", false
}
