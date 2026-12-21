package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// GenerationLogs 承接用户图片/视频生成历史记录读写；用户上下文由 bootstrap 注入。
type GenerationLogs struct {
	store             *gorm.DB
	userIDFromContext func(ctx context.Context) (string, bool)
}

func NewGenerationLogs(store *gorm.DB, userIDFromContext func(ctx context.Context) (string, bool)) GenerationLogs {
	return GenerationLogs{store: store, userIDFromContext: userIDFromContext}
}

func (svc GenerationLogs) currentUserID(ctx context.Context) (string, error) {
	if svc.userIDFromContext == nil {
		return "", errors.New(kernel.MsgLoginRequired)
	}
	id, ok := svc.userIDFromContext(ctx)
	if !ok || id == "" {
		return "", errors.New(kernel.MsgLoginRequired)
	}
	return id, nil
}

func (svc GenerationLogs) CurrentUserVideoGenerationLogs(ctx context.Context) ([]json.RawMessage, error) {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	logs, err := generationrepository.NewStore(store).ListVideoGenerationLogs(userID, generationsvc.GenerationLogLimit)
	if err != nil {
		return nil, err
	}
	return generationsvc.VideoGenerationPayloads(logs), nil
}

func (svc GenerationLogs) SaveCurrentUserVideoGenerationLogs(ctx context.Context, raws []json.RawMessage) ([]json.RawMessage, error) {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	logs := make([]generationdto.VideoGenerationLog, 0, len(raws))
	for _, raw := range raws {
		log := videoGenerationLogFromPayload(raw)
		if log.ID != "" {
			logs = append(logs, log)
		}
	}
	if err := generationrepository.NewStore(store).UpsertVideoGenerationLogs(userID, logs); err != nil {
		return nil, err
	}
	return generationsvc.VideoGenerationPayloads(logs), nil
}

func (svc GenerationLogs) DeleteCurrentUserVideoGenerationLog(ctx context.Context, id string) error {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	return generationrepository.NewStore(store).SoftDeleteVideoGenerationLog(userID, strings.TrimSpace(id), kernel.Now())
}

func (svc GenerationLogs) DeleteCurrentUserVideoGenerationLogs(ctx context.Context, ids []string) error {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	return generationrepository.NewStore(store).SoftDeleteVideoGenerationLogs(userID, ids, kernel.Now())
}

func (svc GenerationLogs) CurrentUserImageGenerationLogs(ctx context.Context) ([]json.RawMessage, error) {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	logs, err := generationrepository.NewStore(store).ListImageGenerationLogs(userID, generationsvc.GenerationLogLimit)
	if err != nil {
		return nil, err
	}
	return generationsvc.ImageGenerationPayloads(logs), nil
}

func (svc GenerationLogs) SaveCurrentUserImageGenerationLogs(ctx context.Context, raws []json.RawMessage) ([]json.RawMessage, error) {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	logs := make([]generationdto.ImageGenerationLog, 0, len(raws))
	for _, raw := range raws {
		log := imageGenerationLogFromPayload(raw)
		if log.ID != "" {
			logs = append(logs, log)
		}
	}
	if err := generationrepository.NewStore(store).UpsertImageGenerationLogs(userID, logs); err != nil {
		return nil, err
	}
	return generationsvc.ImageGenerationPayloads(logs), nil
}

func (svc GenerationLogs) DeleteCurrentUserImageGenerationLog(ctx context.Context, id string) error {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	return generationrepository.NewStore(store).SoftDeleteImageGenerationLog(userID, strings.TrimSpace(id), kernel.Now())
}

func (svc GenerationLogs) DeleteCurrentUserImageGenerationLogs(ctx context.Context, ids []string) error {
	userID, err := svc.currentUserID(ctx)
	if err != nil {
		return err
	}
	store := svc.store
	generationsvc.CleanupGenerationLogs(store)
	return generationrepository.NewStore(store).SoftDeleteImageGenerationLogs(userID, ids, kernel.Now())
}

func videoGenerationLogFromPayload(raw json.RawMessage) generationdto.VideoGenerationLog {
	record := generationsvc.ParseGenerationLogRecord(raw)
	task := generationsvc.GenerationLogRecord(record["task"])
	video := generationsvc.GenerationLogRecord(record["video"])
	current := kernel.Now()
	createdAt := generationsvc.GenerationLogCreatedAt(record)
	if createdAt == "" {
		createdAt = current
	}
	return generationdto.VideoGenerationLog{
		ID:          generationsvc.GenerationLogString(record["id"]),
		TaskID:      generationsvc.GenerationLogString(task["id"]),
		VideoID:     generationsvc.FirstGenerationLogValue(generationsvc.GenerationLogString(task["video_id"]), generationsvc.GenerationLogString(video["id"])),
		Status:      generationsvc.GenerationLogString(record["status"]),
		PayloadJSON: string(raw),
		CreatedAt:   createdAt,
		UpdatedAt:   current,
		DeletedAt:   "",
	}
}

func imageGenerationLogFromPayload(raw json.RawMessage) generationdto.ImageGenerationLog {
	record := generationsvc.ParseGenerationLogRecord(raw)
	task := generationsvc.GenerationLogRecord(record["task"])
	image := generationsvc.FirstGenerationLogRecord(record["image"], record["result"], record["output"])
	current := kernel.Now()
	createdAt := generationsvc.GenerationLogCreatedAt(record)
	if createdAt == "" {
		createdAt = current
	}
	return generationdto.ImageGenerationLog{
		ID:          generationsvc.GenerationLogString(record["id"]),
		TaskID:      generationsvc.GenerationLogString(task["id"]),
		ImageID:     generationsvc.FirstGenerationLogValue(generationsvc.GenerationLogString(image["id"]), generationsvc.GenerationLogString(image["storageKey"]), generationsvc.GenerationLogString(image["url"])),
		Status:      generationsvc.GenerationLogString(record["status"]),
		PayloadJSON: string(raw),
		CreatedAt:   createdAt,
		UpdatedAt:   current,
		DeletedAt:   "",
	}
}
