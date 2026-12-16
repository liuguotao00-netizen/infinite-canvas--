package service

import (
	"context"
	"errors"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const resourceDeletionLease = 2 * time.Minute
const adminResourceDeleteBatchLimit = 100

// StartResourceDeletionWorker 后台排空资源物理删除 outbox。
func StartResourceDeletionWorker(ctx context.Context) {
	go func() {
		drainResourceDeletionJobs(32)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				drainResourceDeletionJobs(32)
			}
		}
	}()
}

func drainResourceDeletionJobs(limit int) {
	owner := newID("delw")
	for index := 0; index < limit; index++ {
		job, err := repository.ClaimNextResourceDeletionJob(owner, resourceDeletionLease)
		if err != nil {
			log.Printf("resource deletion claim: %v", err)
			return
		}
		if job == nil {
			return
		}
		if err := executeResourceDeletionJob(job); err != nil {
			delay := resourceDeletionRetryDelay(job.Attempts)
			if retryErr := repository.RetryResourceDeletionJob(job.ID, owner, err.Error(), time.Now().UTC().Add(delay)); retryErr != nil {
				log.Printf("resource deletion retry %s: %v", job.ID, retryErr)
			}
			continue
		}
		if err := repository.CompleteResourceDeletionJob(job.ID, owner); err != nil {
			log.Printf("resource deletion complete %s: %v", job.ID, err)
		}
	}
}

func executeResourceDeletionJob(job *model.ResourceDeletionJob) error {
	if job == nil {
		return errors.New("删除任务为空")
	}
	objectKey := strings.TrimSpace(job.ObjectKey)
	if objectKey == "" {
		return errors.New("删除任务缺少 objectKey")
	}
	if job.Endpoint == repository.LocalPlaybackEndpointSentinel() {
		return deleteLocalPlaybackObject(objectKey)
	}
	resource := model.Resource{
		ID:               job.ResourceID,
		UserID:           job.UserID,
		Provider:         job.Provider,
		Endpoint:         job.Endpoint,
		Bucket:           job.Bucket,
		StorageSettingID: job.StorageSettingID,
		ObjectKey:        objectKey,
	}
	return deleteResourceBytes(resource)
}

func resourceDeletionRetryDelay(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	seconds := math.Min(math.Pow(2, float64(attempts)), 300)
	return time.Duration(seconds) * time.Second
}

func resourceStorageIdentity(resource model.Resource) string {
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	if provider == "" || provider == "local-disk" {
		provider = "local"
	}
	return strings.Join([]string{provider, strings.TrimSpace(resource.Endpoint), strings.TrimSpace(resource.Bucket), strings.TrimSpace(resource.ObjectKey)}, "\x00")
}

func buildResourceDeletionJobs(resources []model.Resource) ([]model.ResourceDeletionJob, error) {
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ID)
	}
	physical := map[string]model.Resource{}
	for _, resource := range resources {
		if strings.TrimSpace(resource.ObjectKey) == "" {
			continue
		}
		shared, err := repository.ResourceStorageReferenceCount(resource, ids)
		if err != nil {
			return nil, err
		}
		if shared > 0 {
			continue
		}
		physical[resourceStorageIdentity(resource)] = resource
	}
	keys := make([]string, 0, len(physical))
	for key := range physical {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	now := time.Now().UTC()
	jobs := make([]model.ResourceDeletionJob, 0, len(keys)*2)
	for _, key := range keys {
		resource := physical[key]
		jobs = append(jobs, resourceObjectDeletionJob(resource, resource.ObjectKey, now, false))
		if resource.PlaybackStatus == model.PlaybackStatusReady &&
			strings.TrimSpace(resource.PlaybackObjectKey) != "" &&
			resource.PlaybackObjectKey != resource.ObjectKey {
			localPlayback := strings.EqualFold(strings.TrimSpace(resource.Provider), "local") ||
				resource.Provider == "" ||
				resource.Provider == localStorageProviderID ||
				resource.Provider == model.StorageProviderTypeLocal
			jobs = append(jobs, resourceObjectDeletionJob(resource, resource.PlaybackObjectKey, now, localPlayback))
		}
	}
	return jobs, nil
}

func resourceObjectDeletionJob(resource model.Resource, objectKey string, now time.Time, localPlayback bool) model.ResourceDeletionJob {
	endpoint := resource.Endpoint
	if localPlayback {
		endpoint = repository.LocalPlaybackEndpointSentinel()
	}
	return model.ResourceDeletionJob{
		ID:               newID("rdel"),
		UserID:           resource.UserID,
		ResourceID:       resource.ID,
		Provider:         resource.Provider,
		Endpoint:         endpoint,
		Bucket:           resource.Bucket,
		StorageSettingID: resource.StorageSettingID,
		ObjectKey:        objectKey,
		Status:           model.ResourceDeletionStatusPending,
		NextAttemptAt:    now,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
}

func adminResourceDisplayName(user model.User) string {
	name := strings.TrimSpace(user.Username)
	if name != "" {
		return name
	}
	return user.ID
}

func resolveAdminStorageUserIDs(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if user, ok, err := repository.GetUserByID(raw); err != nil {
		return nil, err
	} else if ok {
		return []string{user.ID}, nil
	}
	return repository.UserIDsMatchingKeyword(raw, 50)
}
