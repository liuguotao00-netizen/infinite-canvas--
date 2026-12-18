package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/repository"
)

const storageOverLimitGracePeriod = 7 * 24 * time.Hour
const storageStatusCacheTTL = 15 * time.Second

type AccountFileStorageUsage struct {
	UsedBytes      int64      `json:"usedBytes"`
	BaseBytes      int64      `json:"baseBytes"`
	GrantedBytes   int64      `json:"grantedBytes"`
	TotalBytes     int64      `json:"totalBytes"`
	Unlimited      bool       `json:"unlimited"`
	OverLimit      bool       `json:"overLimit"`
	OverLimitSince *time.Time `json:"overLimitSince,omitempty"`
	ReadOnlyAt     *time.Time `json:"readOnlyAt,omitempty"`
	ReadOnly       bool       `json:"readOnly"`
	NextExpiresAt  *time.Time `json:"nextExpiresAt,omitempty"`
}

type storageStatusEntry struct {
	value   AccountFileStorageUsage
	expires time.Time
}

var (
	storageStatusMu    sync.Mutex
	storageStatusCache = map[string]storageStatusEntry{}
)

func EffectiveFileQuotaBytes(userID string, baseBytes int64, now time.Time) (total int64, granted int64, nextExpiry *time.Time, unlimited bool, err error) {
	granted, nextExpiry, err = repository.SumActiveStorageGrantBytes(userID, now)
	if err != nil {
		return 0, 0, nil, false, err
	}
	return capStoredFileLimit(baseBytes + granted), granted, nextExpiry, false, nil
}

func ComputeAccountFileStorageUsage(userID string, now time.Time, observe bool) (*AccountFileStorageUsage, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	settings = normalizeSettings(settings)
	policy := normalizeRuntimePolicy(settings.Private.Runtime)
	used, err := repository.SumStorageBytesByUser(userID)
	if err != nil {
		return nil, err
	}
	total, granted, nextExpiry, unlimited, err := EffectiveFileQuotaBytes(userID, policyFileQuotaBytes(policy.Resource), now)
	if err != nil {
		return nil, err
	}
	usage := &AccountFileStorageUsage{
		UsedBytes:     used,
		BaseBytes:     policyFileQuotaBytes(policy.Resource),
		GrantedBytes:  granted,
		TotalBytes:    total,
		Unlimited:     unlimited,
		NextExpiresAt: nextExpiry,
	}
	if unlimited {
		return usage, nil
	}
	usage.OverLimit = used > total
	state, err := repository.GetUserStorageState(userID)
	if err != nil {
		return nil, err
	}
	if !usage.OverLimit {
		if observe && state != nil && state.OverLimitSince != "" {
			_ = repository.ClearUserStorageOverLimit(userID, now)
		}
		return usage, nil
	}
	var since time.Time
	if state == nil || state.OverLimitSince == "" {
		if observe {
			if err := repository.MarkUserStorageOverLimit(userID, now); err != nil {
				return nil, err
			}
			since = now
		}
	} else {
		since, _ = time.Parse(time.RFC3339, state.OverLimitSince)
		if since.IsZero() {
			since = now
		}
	}
	if !since.IsZero() {
		readOnlyAt := since.Add(storageOverLimitGracePeriod)
		usage.OverLimitSince = &since
		usage.ReadOnlyAt = &readOnlyAt
		usage.ReadOnly = !now.Before(readOnlyAt)
	}
	return usage, nil
}

func CachedAccountFileStorageUsage(userID string) (AccountFileStorageUsage, error) {
	now := time.Now()
	storageStatusMu.Lock()
	entry, ok := storageStatusCache[userID]
	storageStatusMu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.value, nil
	}
	usage, err := ComputeAccountFileStorageUsage(userID, now, true)
	if err != nil {
		return AccountFileStorageUsage{}, err
	}
	storeStorageStatus(userID, *usage)
	return *usage, nil
}

func storeStorageStatus(userID string, value AccountFileStorageUsage) {
	storageStatusMu.Lock()
	defer storageStatusMu.Unlock()
	if len(storageStatusCache) >= 4096 {
		storageStatusCache = map[string]storageStatusEntry{}
	}
	storageStatusCache[userID] = storageStatusEntry{value: value, expires: time.Now().Add(storageStatusCacheTTL)}
}

func InvalidateStorageStatus(userID string) {
	storageStatusMu.Lock()
	defer storageStatusMu.Unlock()
	delete(storageStatusCache, userID)
}

func RequireStorageWritable(userID string) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	usage, err := CachedAccountFileStorageUsage(userID)
	if err != nil {
		return err
	}
	if !usage.ReadOnly {
		return nil
	}
	msg := fmt.Sprintf("账号文件已超出容量且宽限期已结束，当前为只读状态。请删除素材腾出空间或购买存储空间")
	return storageReadOnlyError{message: msg, used: usage.UsedBytes, total: usage.TotalBytes, readOnlyAt: usage.ReadOnlyAt}
}

type storageReadOnlyError struct {
	message    string
	used       int64
	total      int64
	readOnlyAt *time.Time
}

func (e storageReadOnlyError) Error() string { return e.message }
func (e storageReadOnlyError) Code() string  { return "storage_read_only" }

type storageCapacityError struct {
	message string
	code    string
}

func (e storageCapacityError) Error() string { return e.message }
func (e storageCapacityError) Code() string {
	if e.code == "" {
		return "storage_capacity_exceeded"
	}
	return e.code
}

type admitSkipKey struct{}

// WithAdmitSkipped 标记上下文已完成容量预留（分片 complete 消费预留时跳过二次 admit）。
func WithAdmitSkipped(ctx context.Context) context.Context {
	return context.WithValue(ctx, admitSkipKey{}, true)
}

func AdmitFileUpload(ctx context.Context, incomingBytes int64, generated bool) error {
	if skipped, _ := ctx.Value(admitSkipKey{}).(bool); skipped {
		return nil
	}
	userID := ""
	if user, ok := UserFromContext(ctx); ok {
		userID = user.ID
	}
	return withStorageQuota(userID, func() error {
		return admitFileUploadLocked(ctx, incomingBytes, generated)
	})
}

func admitFileUploadLocked(ctx context.Context, incomingBytes int64, generated bool) error {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil
	}
	if err := RequireStorageWritable(user.ID); err != nil {
		return err
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return err
	}
	settings = normalizeSettings(settings)
	policy := normalizeRuntimePolicy(settings.Private.Runtime)
	maxFile := megabytes(policy.Resource.ResourceUploadMB)
	if generated {
		maxFile = megabytes(policy.Resource.GeneratedFileMB)
	}
	if maxFile > 0 {
		if generated {
			if incomingBytes > maxFile {
				return storageCapacityError{message: fmt.Sprintf("单个生成文件必须不超过 %dMB", policy.Resource.GeneratedFileMB), code: "upload_file_too_large"}
			}
		} else if incomingBytes >= maxFile {
			return storageCapacityError{message: fmt.Sprintf("单个上传文件必须小于 %dMB", policy.Resource.ResourceUploadMB), code: "upload_file_too_large"}
		}
	}

	now := time.Now().UTC()
	day := now.Format("2006-01-02")
	dailyLimit := megabytes(policy.Resource.DailyUploadMB)
	if dailyLimit > 0 {
		if err := repository.ReserveDailyUploadBytes(user.ID, day, incomingBytes, dailyLimit); err != nil {
			if errors.Is(err, repository.ErrDailyUploadLimitExceeded) {
				return storageCapacityError{message: err.Error(), code: "daily_upload_exceeded"}
			}
			return err
		}
	}

	total, _, _, _, err := EffectiveFileQuotaBytes(user.ID, policyFileQuotaBytes(policy.Resource), now)
	if err != nil {
		return err
	}
	used, err := repository.SumStorageBytesByUser(user.ID)
	if err != nil {
		return err
	}
	if used+incomingBytes > total {
		return storageCapacityError{message: "已达到平台存储配额，无法继续上传", code: "storage_capacity_exceeded"}
	}
	InvalidateStorageStatus(user.ID)
	return nil
}
