package service

import (
	"fmt"
	"log/slog"

	storagedto "mfncanvas/internal/modules/storage/dto"

	storagerepository "mfncanvas/internal/modules/storage/repository"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/storage"
	"strings"
	"time"

	"gorm.io/gorm"
)

const ResourceOffloadLocalRetention = 15 * time.Minute

func CleanupResourceOffloadLocals(store *gorm.DB) {
	now := time.Now().UTC()
	jobs, err := storagerepository.NewStore(store).ListDoneResourceOffloadJobsForCleanup(now, config.InstanceID(), 20)
	if err != nil {
		slog.Warn(fmt.Sprintf("resource offload cleanup: %v", err))
		return
	}
	for _, job := range jobs {
		referenced, refErr := storagerepository.NewStore(store).ResourceLocalObjectReferenced(job.LocalObjectKey)
		if refErr != nil {
			continue
		}
		if !referenced && !RemoveUnreferencedLocalObject(store, job.LocalObjectKey, job.LocalPlaybackKey) {
			continue
		}
		_ = storagerepository.NewStore(store).MarkResourceOffloadLocalDeleted(job.ID, time.Now().UTC())
	}
}

func RemoveUnreferencedLocalObject(store *gorm.DB, objectKey, playbackKey string) bool {
	if strings.TrimSpace(objectKey) == "" {
		return false
	}
	referenced, err := storagerepository.NewStore(store).ResourceLocalObjectReferenced(objectKey)
	if err != nil || referenced {
		return false
	}
	if err := DeleteLocalObject(objectKey); err != nil {
		slog.Warn(fmt.Sprintf("resource offload local cleanup: %v", err))
		return false
	}
	if playbackKey != "" {
		if err := DeleteLocalPlaybackObject(playbackKey); err != nil {
			slog.Warn(fmt.Sprintf("resource offload playback cleanup: %v", err))
			return false
		}
	}
	return true
}

func FinishResourceOffload(store *gorm.DB, job *storagedto.ResourceOffloadJob, status storagedto.ResourceOffloadStatus, message string) error {
	_, err := storagerepository.NewStore(store).UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": status, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC(),
	})
	return err
}

func DeferResourceOffload(store *gorm.DB, job *storagedto.ResourceOffloadJob, code, message string, delay time.Duration) error {
	now := time.Now().UTC()
	_, err := storagerepository.NewStore(store).UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status":          storagedto.ResourceOffloadPending,
		"next_attempt_at": now.Add(delay), "last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
	})
	return err
}

func ResourceStoredLocally(provider string) bool {
	return storage.IsLocalProvider(provider)
}

func MarkResourceOffloadRetry(store *gorm.DB, job *storagedto.ResourceOffloadJob, attempts int, code, message string) error {
	now := time.Now().UTC()
	if attempts >= 12 {
		return MarkResourceOffloadFailed(store, job, attempts, code, message)
	}
	next := now.Add(time.Duration(minInt(attempts, 10)) * time.Minute)
	_, err := storagerepository.NewStore(store).UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": storagedto.ResourceOffloadPending, "attempts": attempts, "next_attempt_at": next,
		"last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
	})
	return err
}

func MarkResourceOffloadFailed(store *gorm.DB, job *storagedto.ResourceOffloadJob, attempts int, code, message string) error {
	_, err := storagerepository.NewStore(store).UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": storagedto.ResourceOffloadFailed, "attempts": attempts,
		"last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil,
		"updated_at": time.Now().UTC(),
	})
	return err
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
