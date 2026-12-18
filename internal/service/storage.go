package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/storage"
)

// UploadedStorageObject 上传存储对象返回结果。
type UploadedStorageObject struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	StorageKey string `json:"storageKey"`
	Bytes      int64  `json:"bytes"`
	MimeType   string `json:"mimeType"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// UploadMediaMeta 对齐影策：上传时由前端上报的媒体规格。
type UploadMediaMeta struct {
	Width      int
	Height     int
	DurationMs int64
}

type storageObjectStream struct {
	Body          io.ReadCloser
	StatusCode    int
	ContentLength int64
	ContentRange  string
	AcceptRanges  bool
	MimeType      string
}

// StorageObjectStream 对外暴露的资源字节流。
type StorageObjectStream = storageObjectStream

// StorageCapacityResult 存储容量统计结果。
type StorageCapacityResult struct {
	Bytes        int64  `json:"bytes"`
	LimitBytes   int64  `json:"limitBytes"`
	OverLimit    bool   `json:"overLimit"`
	CheckedAt    string `json:"checkedAt"`
	ProviderName string `json:"providerName"`
}

const defaultStorageCapacityLimitBytes int64 = 9 * 1024 * 1024 * 1024

var (
	storageCapacityCron *cron.Cron
	storageCapacityOnce sync.Once
	storageCapacityMu   sync.Mutex
)

// HasAdminStorageProvider 检查管理员是否配置了有效的对象存储。
func HasAdminStorageProvider(storage model.PrivateStorageSetting) bool {
	for _, provider := range storage.Providers {
		if provider.Enabled && storageProviderConfigured(provider) {
			return true
		}
	}
	return false
}

func canUseGlobalStorage(ctx context.Context, storage model.PrivateStorageSetting) bool {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" || user.Role == model.UserRoleGuest {
		return false
	}
	_ = storage
	return user.Role != model.UserRoleGuest
}

// HasActiveCloudStorage 判断当前请求是否有可用的系统存储（含本机 Resource / 本地盘）。
func HasActiveCloudStorage(ctx context.Context) (bool, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return false, err
	}
	settings = normalizeSettings(settings)
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	// 影策同构：登录用户始终可写服务端存储（无 OSS 时本机 Resource）。
	return canUseGlobalStorage(ctx, storage), nil
}

// PublicStorageConfig 返回公开存储配置。
func PublicStorageConfig() (model.PublicStorageConfig, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.PublicStorageConfig{}, err
	}
	settings = normalizeSettings(settings)
	storage := normalizePrivateStorageSetting(settings.Private.Storage)

	mode := "server_local"
	if HasAdminStorageProvider(storage) {
		mode = "server_sqlite_s3"
	}

	return model.PublicStorageConfig{
		PublicStorageSetting: model.PublicStorageSetting{Mode: mode},
		AgentHistoryMB:       requireRuntimePolicy().Resource.AgentHistoryMB,
	}, nil
}

// UserStorageUsageFile 文件存储占用（账号级）。
type UserStorageUsageFile struct {
	Used           int64  `json:"used"`
	Base           int64  `json:"base"`
	Granted        int64  `json:"granted"`
	Total          int64  `json:"total"`
	Unlimited      bool   `json:"unlimited"`
	OverLimit      bool   `json:"overLimit"`
	ReadOnly       bool   `json:"readOnly"`
	OverLimitSince string `json:"overLimitSince,omitempty"`
	ReadOnlyAt     string `json:"readOnlyAt,omitempty"`
}

// UserStorageUsageDaily 当日上传占用。
type UserStorageUsageDaily struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
}

// UserStorageUsageStructured 结构化数据占用（画布 + 素材）。
type UserStorageUsageStructured struct {
	Used        int64 `json:"used"`
	Limit       int64 `json:"limit"`
	CanvasCount int64 `json:"canvasCount"`
	CanvasLimit int64 `json:"canvasLimit"`
	AssetCount  int64 `json:"assetCount"`
	AssetLimit  int64 `json:"assetLimit"`
}

// UserStorageUsageTask 任务数据占用。
type UserStorageUsageTask struct {
	Bytes      int64 `json:"bytes"`
	BytesLimit int64 `json:"bytesLimit"`
	Count      int64 `json:"count"`
	CountLimit int64 `json:"countLimit"`
}

// UserStorageUsageMembership 会员/用户组状态。
type UserStorageUsageMembership struct {
	Active         bool   `json:"active"`
	BaseGroup      string `json:"baseGroup"`
	EffectiveGroup string `json:"effectiveGroup"`
	EndsAt         string `json:"endsAt"`
	BadgeLabel     string `json:"badgeLabel"`
	BadgeStyle     string `json:"badgeStyle"`
}

// UserStorageUsage 当前登录用户的分层存储占用。
type UserStorageUsage struct {
	File                    UserStorageUsageFile       `json:"file"`
	Daily                   UserStorageUsageDaily      `json:"daily"`
	Structured              UserStorageUsageStructured `json:"structured"`
	Task                    UserStorageUsageTask       `json:"task"`
	Membership              UserStorageUsageMembership `json:"membership"`
	Credits                 model.CreditAccountPublic  `json:"credits"`
	RecycleBinRetentionDays int                        `json:"recycleBinRetentionDays"`
}

// CurrentUserStorageUsage 返回当前登录用户的分层存储占用（硬切，无顶层 quotaBytes）。
func CurrentUserStorageUsage(ctx context.Context) (UserStorageUsage, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return UserStorageUsage{}, errors.New(MsgLoginRequired)
	}
	now := time.Now()
	fileUsage, err := ComputeAccountFileStorageUsage(user.ID, now, true)
	if err != nil {
		return UserStorageUsage{}, err
	}
	storeStorageStatus(user.ID, *fileUsage)
	settings, err := repository.GetSettings()
	if err != nil {
		return UserStorageUsage{}, err
	}
	settings = normalizeSettings(settings)
	policy := normalizeRuntimePolicy(settings.Private.Runtime)
	day := now.UTC().Format("2006-01-02")
	dailyUsed, err := repository.GetDailyUploadBytes(user.ID, day)
	if err != nil {
		return UserStorageUsage{}, err
	}
	file := UserStorageUsageFile{
		Used: fileUsage.UsedBytes, Base: fileUsage.BaseBytes, Granted: fileUsage.GrantedBytes,
		Total: fileUsage.TotalBytes, Unlimited: fileUsage.Unlimited, OverLimit: fileUsage.OverLimit,
		ReadOnly: fileUsage.ReadOnly,
	}
	if fileUsage.OverLimitSince != nil {
		file.OverLimitSince = fileUsage.OverLimitSince.UTC().Format(time.RFC3339)
	}
	if fileUsage.ReadOnlyAt != nil {
		file.ReadOnlyAt = fileUsage.ReadOnlyAt.UTC().Format(time.RFC3339)
	}
	canvasBytes, _ := repository.SumCanvasProjectDataBytes(user.ID)
	assetBytes, _ := repository.SumAssetPayloadBytes(user.ID)
	canvasCount, _ := repository.CountCanvasProjects(user.ID)
	assetCount, _ := repository.CountAssets(user.ID)
	taskBytes, _ := repository.SumUserTaskBytes(user.ID)
	taskCount, _ := repository.CountUserTasks(user.ID)
	fullUser, _, _ := repository.GetUserByID(user.ID)
	membership := PublicUserGroupFor(fullUser)
	account, _ := repository.GetOrCreateCreditAccount(user.ID)
	return UserStorageUsage{
		File:  file,
		Daily: UserStorageUsageDaily{Used: dailyUsed, Limit: megabytes(policy.Resource.DailyUploadMB)},
		Structured: UserStorageUsageStructured{
			Used: canvasBytes + assetBytes, Limit: megabytes(policy.Resource.StructuredDataMB),
			CanvasCount: canvasCount, CanvasLimit: policy.Resource.CanvasCount,
			AssetCount: assetCount, AssetLimit: policy.Resource.AssetCount,
		},
		Task: UserStorageUsageTask{
			Bytes: taskBytes, BytesLimit: gigabytes(policy.Resource.TaskDataGB),
			Count: taskCount, CountLimit: policy.Resource.TaskCount,
		},
		Membership: UserStorageUsageMembership{
			Active: membership.MembershipEndsAt != "", BaseGroup: firstNonEmpty(fullUser.UserGroup, model.DefaultUserGroupCode),
			EffectiveGroup: membership.Code, EndsAt: membership.MembershipEndsAt,
			BadgeLabel: membership.BadgeLabel, BadgeStyle: membership.BadgeStyle,
		},
		Credits:                 repository.CreditAccountPublic(account),
		RecycleBinRetentionDays: policy.Resource.RecycleBinRetentionDays,
	}, nil
}

// AdminStorageObjectItem 管理端存储资源列表项。
type AdminStorageObjectItem struct {
	ID         string    `json:"id"`
	ProviderID string    `json:"providerId"`
	Provider   string    `json:"provider"`
	Vendor     string    `json:"vendor"`
	Endpoint   string    `json:"endpoint"`
	Bucket     string    `json:"bucket"`
	ObjectKey  string    `json:"objectKey"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	FileURL    string    `json:"fileUrl"`
	MimeType   string    `json:"mimeType"`
	Bytes      int64     `json:"bytes"`
	Size       int64     `json:"size"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	DurationMs int64     `json:"durationMs"`
	CreatedBy  string    `json:"createdBy"`
	UserID     string    `json:"userId"`
	UserName   string    `json:"userName"`
	CreatedAt  time.Time `json:"createdAt"`
}

// AdminStorageObjectList 管理端存储资源分页结果。
type AdminStorageObjectList struct {
	Items []AdminStorageObjectItem `json:"items"`
	Total int64                    `json:"total"`
	Bytes int64                    `json:"bytes"`
}

// AdminStorageStats 管理端存储统计。
type AdminStorageStatsResult struct {
	ObjectCount   int64                              `json:"objectCount"`
	ResourceCount int64                              `json:"resourceCount"`
	ReadyCount    int64                              `json:"readyCount"`
	Bytes         int64                              `json:"bytes"`
	LogicalBytes  int64                              `json:"logicalBytes"`
	PhysicalBytes int64                              `json:"physicalBytes"`
	LocalBytes    int64                              `json:"localBytes"`
	RemoteBytes   int64                              `json:"remoteBytes"`
	ByKind        []repository.ResourceKindStat      `json:"byKind"`
	ByProvider    []repository.ResourceProviderStat  `json:"byProvider"`
	Offload       repository.OffloadJobSummaryResult `json:"offload"`
}

// AdminListStorageObjects 管理端分页列出资源（硬切：resources 表）。
func AdminListStorageObjects(query model.Query) (AdminStorageObjectList, error) {
	if raw := strings.TrimSpace(query.UserID); raw != "" {
		ids, err := resolveAdminStorageUserIDs(raw)
		if err != nil {
			return AdminStorageObjectList{}, err
		}
		if len(ids) == 0 {
			return AdminStorageObjectList{Items: []AdminStorageObjectItem{}, Total: 0, Bytes: 0}, nil
		}
		if len(ids) == 1 && ids[0] == raw {
			query.UserID = ids[0]
			query.UserIDs = nil
		} else {
			query.UserID = ""
			query.UserIDs = ids
		}
	}
	rows, total, err := repository.ListResources(query)
	if err != nil {
		return AdminStorageObjectList{}, err
	}
	userIDs := make([]string, 0, len(rows))
	seenUsers := map[string]bool{}
	for _, row := range rows {
		if row.UserID == "" || seenUsers[row.UserID] {
			continue
		}
		seenUsers[row.UserID] = true
		userIDs = append(userIDs, row.UserID)
	}
	users, err := repository.UsersByIDs(userIDs)
	if err != nil {
		return AdminStorageObjectList{}, err
	}
	sumUserID := query.UserID
	if sumUserID == "" && len(query.UserIDs) == 1 {
		sumUserID = query.UserIDs[0]
	}
	bytes, err := repository.SumResourceBytesByUser(sumUserID)
	if err != nil {
		return AdminStorageObjectList{}, err
	}
	items := make([]AdminStorageObjectItem, 0, len(rows))
	for _, row := range rows {
		provider := row.Provider
		if strings.TrimSpace(provider) == "" {
			provider = "local"
		}
		userName := row.UserID
		if user, ok := users[row.UserID]; ok {
			userName = adminResourceDisplayName(user)
		}
		items = append(items, AdminStorageObjectItem{
			ID: row.ID, ProviderID: provider, Provider: provider, Vendor: provider,
			Endpoint: row.Endpoint, Bucket: row.Bucket, ObjectKey: row.ObjectKey,
			Kind: row.Kind, Status: string(row.Status), FileURL: ResourceFileURL(row.ID),
			MimeType: row.MimeType, Bytes: row.Size, Size: row.Size,
			Width: row.Width, Height: row.Height, DurationMs: row.DurationMs,
			CreatedBy: row.UserID, UserID: row.UserID, UserName: userName, CreatedAt: row.CreatedAt,
		})
	}
	return AdminStorageObjectList{Items: items, Total: total, Bytes: bytes}, nil
}

func AdminStorageStats() (AdminStorageStatsResult, error) {
	summary, err := repository.ResourceStorageSummaryStats()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	byKind, err := repository.ResourceKindStats()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	byProvider, err := repository.ResourceProviderStats()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	offload, err := repository.OffloadJobSummary()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	return AdminStorageStatsResult{
		ObjectCount: summary.ObjectCount, ResourceCount: summary.ResourceCount, ReadyCount: summary.ReadyCount,
		Bytes: summary.Bytes, LogicalBytes: summary.LogicalBytes, PhysicalBytes: summary.PhysicalBytes,
		LocalBytes: summary.LocalBytes, RemoteBytes: summary.RemoteBytes,
		ByKind: byKind, ByProvider: byProvider, Offload: offload,
	}, nil
}

// AdminDeleteStorageBlockedItem 无法删除的资源及引用原因。
type AdminDeleteStorageBlockedItem struct {
	ID         string                        `json:"id"`
	Reason     string                        `json:"reason"`
	References []repository.StorageObjectRef `json:"references"`
}

// AdminDeleteStorageResult 批量删除存储资源结果。
type AdminDeleteStorageResult struct {
	Deleted []string                        `json:"deleted"`
	Blocked []AdminDeleteStorageBlockedItem `json:"blocked"`
}

func AdminDeleteStorageObjects(ids []string) (AdminDeleteStorageResult, error) {
	unique := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) > adminResourceDeleteBatchLimit {
		return AdminDeleteStorageResult{}, errors.New("单次最多删除 100 条资源")
	}
	var result AdminDeleteStorageResult
	err := withStorageQuota("__admin__", func() error {
		deleted := []string{}
		blocked := []AdminDeleteStorageBlockedItem{}
		toDelete := make([]model.Resource, 0, len(unique))
		for _, id := range unique {
			resource, getErr := repository.GetResource(id)
			if getErr != nil {
				if errors.Is(getErr, gorm.ErrRecordNotFound) {
					deleted = append(deleted, id)
					continue
				}
				blocked = append(blocked, AdminDeleteStorageBlockedItem{ID: id, Reason: getErr.Error(), References: []repository.StorageObjectRef{}})
				continue
			}
			refs, refErr := repository.ListStorageObjectReferences(id)
			if refErr != nil {
				blocked = append(blocked, AdminDeleteStorageBlockedItem{ID: id, Reason: refErr.Error(), References: []repository.StorageObjectRef{}})
				continue
			}
			if len(refs) > 0 {
				refItems := make([]repository.StorageObjectRef, 0, len(refs))
				for _, ref := range refs {
					refItems = append(refItems, repository.StorageObjectRef{Kind: ref.Kind, ID: ref.ID, Title: ref.Title})
				}
				blocked = append(blocked, AdminDeleteStorageBlockedItem{
					ID:         id,
					Reason:     "资源仍被引用，无法删除",
					References: refItems,
				})
				continue
			}
			toDelete = append(toDelete, resource)
		}
		if len(toDelete) > 0 {
			jobs, jobErr := buildResourceDeletionJobs(toDelete)
			if jobErr != nil {
				return jobErr
			}
			if delErr := repository.HardDeleteResourcesWithJobs(toDelete, jobs); delErr != nil {
				return delErr
			}
			for _, resource := range toDelete {
				deleted = append(deleted, resource.ID)
			}
			if len(jobs) > 0 {
				go drainResourceDeletionJobs(len(jobs))
			}
		}
		result = AdminDeleteStorageResult{Deleted: deleted, Blocked: blocked}
		return nil
	})
	if err != nil {
		return AdminDeleteStorageResult{}, err
	}
	return result, nil
}

func deleteResourceBytes(resource model.Resource) error {
	if resource.PlaybackObjectKey != "" {
		_ = deleteLocalPlaybackObject(resource.PlaybackObjectKey)
	}
	provider, err := storageProviderForResource(resource)
	if err != nil {
		return err
	}
	if provider.Type == model.StorageProviderTypeLocal {
		return deleteLocalObject(resource.ObjectKey)
	}
	return deleteStorageObjectData(provider, resource.ObjectKey)
}

// UploadStorageObject 上传对象到系统存储。
func UploadStorageObject(ctx context.Context, filename string, contentType string, data []byte, meta ...UploadMediaMeta) (UploadedStorageObject, error) {
	return UploadStorageObjectWithProvider(ctx, filename, contentType, data, meta...)
}

// UploadStorageObjectWithProvider 登录用户硬切写入 Resource。
func UploadStorageObjectWithProvider(ctx context.Context, filename string, contentType string, data []byte, meta ...UploadMediaMeta) (UploadedStorageObject, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return UploadedStorageObject{}, err
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	if !canUseGlobalStorage(ctx, storage) {
		return UploadedStorageObject{}, errors.New("服务端对象存储未启用")
	}
	if err := admitStorageUpload(ctx, storage, int64(len(data))); err != nil {
		return UploadedStorageObject{}, err
	}
	user, ok := UserFromContext(ctx)
	if !ok || strings.TrimSpace(user.ID) == "" {
		return UploadedStorageObject{}, errors.New(MsgLoginRequired)
	}
	idempotencyKey := strings.TrimSpace(headerIdempotencyKey(ctx))
	media := UploadMediaMeta{}
	if len(meta) > 0 {
		media = meta[0]
	}
	stored, err := UploadUserResource(user.ID, filename, contentType, data, idempotencyKey, media.Width, media.Height, media.DurationMs)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	return UploadedStorageObject{
		ID: stored.ID, URL: stored.URL, StorageKey: stored.StorageKey,
		Bytes: stored.Bytes, MimeType: stored.MimeType,
		Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
	}, nil
}

type idempotencyKeyContextType struct{}

// WithIdempotencyKey 将客户端幂等键传入上传上下文。
func WithIdempotencyKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, idempotencyKeyContextType{}, strings.TrimSpace(key))
}

func headerIdempotencyKey(ctx context.Context) string {
	if value, ok := ctx.Value(idempotencyKeyContextType{}).(string); ok {
		return value
	}
	return ""
}

// DeleteStorageObject 删除当前用户自己的 Resource（硬删行 + 物理 outbox；有业务引用则阻断）。
func DeleteStorageObject(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	resource, err := repository.GetResource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if user, ok := UserFromContext(ctx); ok && resource.UserID != "" && resource.UserID != user.ID {
		return errors.New("无权删除该对象")
	}
	refs, refErr := repository.ListStorageObjectReferences(id)
	if refErr != nil {
		return refErr
	}
	if len(refs) > 0 {
		return errors.New("资源仍被引用，无法删除")
	}
	jobs, jobErr := buildResourceDeletionJobs([]model.Resource{resource})
	if jobErr != nil {
		return jobErr
	}
	if err := repository.HardDeleteResourcesWithJobs([]model.Resource{resource}, jobs); err != nil {
		return err
	}
	if len(jobs) > 0 {
		go drainResourceDeletionJobs(len(jobs))
	}
	return nil
}

// MeasureAdminStorageProvider 管理员统计存储容量。
func MeasureAdminStorageProvider(index int, providerInput *model.StorageProvider) (StorageCapacityResult, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return StorageCapacityResult{}, err
	}
	settings = normalizeSettings(settings)
	storage := settings.Private.Storage
	if index < 0 || index >= len(storage.Providers) {
		return StorageCapacityResult{}, errors.New("对象存储配置不存在")
	}
	provider := storage.Providers[index]
	if providerInput != nil {
		provider = normalizeStorageProvider(*providerInput)
		provider.SecretAccessKey = storage.Providers[index].SecretAccessKey
		if strings.TrimSpace(providerInput.SecretAccessKey) != "" {
			provider.SecretAccessKey = providerInput.SecretAccessKey
		}
	}
	bytes, err := measureStorageProvider(provider)
	if err != nil {
		return StorageCapacityResult{}, err
	}
	checkedAt := now()
	limit := storage.CapacityLimitBytes
	if limit <= 0 {
		limit = defaultStorageCapacityLimitBytes
	}
	provider.CapacityBytes = bytes
	provider.CapacityCheckedAt = checkedAt
	provider.CapacityExceeded = bytes >= limit
	if provider.CapacityExceeded {
		provider.Enabled = false
	}
	storage.Providers[index] = provider
	settings.Private.Storage = storage
	if _, err := saveSettings(settings, now()); err != nil {
		return StorageCapacityResult{}, err
	}
	return StorageCapacityResult{Bytes: bytes, LimitBytes: limit, OverLimit: provider.CapacityExceeded, CheckedAt: checkedAt, ProviderName: provider.Name}, nil
}

// MeasureAllEnabledStorageProviders 统计所有启用的存储提供商的容量。
func MeasureAllEnabledStorageProviders() {
	settings, err := repository.GetSettings()
	if err != nil {
		log.Printf("storage capacity settings load failed err=%v", err)
		return
	}
	settings = normalizeSettings(settings)
	storage := settings.Private.Storage
	changed := false
	for i, provider := range storage.Providers {
		if !provider.Enabled {
			continue
		}
		bytes, err := measureStorageProvider(provider)
		if err != nil {
			log.Printf("storage capacity measure failed provider=%s err=%v", provider.Name, err)
			continue
		}
		provider.CapacityBytes = bytes
		provider.CapacityCheckedAt = now()
		provider.CapacityExceeded = bytes >= storage.CapacityLimitBytes
		if provider.CapacityExceeded {
			provider.Enabled = false
		}
		storage.Providers[i] = provider
		changed = true
	}
	if changed {
		settings.Private.Storage = storage
		if _, err := saveSettings(settings, now()); err != nil {
			log.Printf("storage capacity settings save failed err=%v", err)
		}
	}
}

// StartStorageCapacityScheduler 启动存储容量定时统计。
func StartStorageCapacityScheduler() {
	storageCapacityOnce.Do(func() {
		storageCapacityCron = cron.New()
		storageCapacityCron.Start()
	})
	RefreshStorageCapacityScheduler()
}

// RefreshStorageCapacityScheduler 刷新存储容量定时统计计划。
func RefreshStorageCapacityScheduler() {
	storageCapacityMu.Lock()
	defer storageCapacityMu.Unlock()
	if storageCapacityCron == nil {
		return
	}
	for _, entry := range storageCapacityCron.Entries() {
		storageCapacityCron.Remove(entry.ID)
	}
	settings, err := repository.GetSettings()
	if err != nil {
		log.Printf("load storage capacity setting failed err=%v", err)
		return
	}
	setting := normalizePrivateStorageSetting(settings.Private.Storage).CapacityCheck
	if setting.Enabled == nil || !*setting.Enabled {
		return
	}
	if _, err := storageCapacityCron.AddFunc(setting.Cron, MeasureAllEnabledStorageProviders); err != nil {
		log.Printf("add storage capacity cron failed cron=%s err=%v", setting.Cron, err)
	}
}

type storageByteRange struct {
	offset int64
	length int64
}

func parseStorageByteRange(value string, size int64) (storageByteRange, bool) {
	value = strings.TrimSpace(value)
	if size <= 0 || !strings.HasPrefix(strings.ToLower(value), "bytes=") {
		return storageByteRange{}, false
	}
	value = strings.TrimSpace(value[len("bytes="):])
	if value == "" || strings.Contains(value, ",") {
		return storageByteRange{}, false
	}
	parts := strings.SplitN(value, "-", 2)
	if len(parts) != 2 {
		return storageByteRange{}, false
	}
	if parts[0] == "" {
		suffix, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || suffix <= 0 {
			return storageByteRange{}, false
		}
		if suffix > size {
			suffix = size
		}
		return storageByteRange{offset: size - suffix, length: suffix}, true
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return storageByteRange{}, false
	}
	end := size - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return storageByteRange{}, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return storageByteRange{offset: start, length: end - start + 1}, true
}

func admitStorageUpload(ctx context.Context, storage model.PrivateStorageSetting, incomingBytes int64) error {
	// 影策同构：无云存储时默认本机落盘，不再要求 ServerPublicBaseURL。
	_ = storage
	return AdmitFileUpload(ctx, incomingBytes, false)
}

func selectStorageProvider(storage model.PrivateStorageSetting) (model.StorageProvider, error) {
	provider, err := selectCloudStorageProvider(storage)
	if err == nil {
		return provider, nil
	}
	if errors.Is(err, errNoCloudStorageProvider) {
		return localDiskProvider(storage), nil
	}
	return model.StorageProvider{}, err
}

func storageProviderConfigured(provider model.StorageProvider) bool {
	if provider.SecretError != "" {
		return false
	}
	if provider.Endpoint == "" {
		return false
	}
	switch provider.Type {
	case model.StorageProviderTypeS3:
		return provider.Bucket != "" && provider.AccessKeyID != "" && provider.SecretAccessKey != ""
	default:
		return false
	}
}

func storageRuntimePolicy() storage.RuntimePolicy {
	policy := requireRuntimePolicy().Storage
	seconds := func(value int, fallback time.Duration) time.Duration {
		if value <= 0 {
			return fallback
		}
		return time.Duration(value) * time.Second
	}
	return storage.RuntimePolicy{
		TransferTimeout:      seconds(policy.TransferTimeoutSeconds, 2*time.Minute),
		AccessURLTTL:         seconds(policy.AccessURLTTLSeconds, 4*time.Hour),
		ProviderAccessURLTTL: seconds(policy.ProviderAccessURLTTLSeconds, 4*time.Hour),
	}
}

func storageSettingsForProvider(provider model.StorageProvider, allowPrivateProxy bool) (storage.Settings, error) {
	if provider.SecretError != "" {
		return storage.Settings{}, errors.New(provider.SecretError)
	}
	if provider.Type == model.StorageProviderTypeLocal {
		return storage.NormalizeSettings(storage.Settings{Provider: model.StorageVendorS3, AllowPrivateProxy: allowPrivateProxy, Runtime: storageRuntimePolicy()}), nil
	}
	return storage.SettingsFromProvider(provider, storageRuntimePolicy(), allowPrivateProxy), nil
}

func storageObjectStreamFromStorage(stream *storage.ObjectStream) storageObjectStream {
	if stream == nil {
		return storageObjectStream{}
	}
	return storageObjectStream{
		Body: stream.Body, StatusCode: stream.StatusCode, ContentLength: stream.ContentLength,
		ContentRange: stream.ContentRange, AcceptRanges: strings.TrimSpace(stream.AcceptRanges) != "",
	}
}

func putStorageObject(provider model.StorageProvider, objectKey string, contentType string, data []byte, payloadHash string) error {
	if provider.Type == model.StorageProviderTypeLocal {
		return putLocalObject(objectKey, data)
	}
	setting, err := storageSettingsForProvider(provider, true)
	if err != nil {
		return err
	}
	_, err = storage.PutObject(setting, objectKey, contentType, int64(len(data)), bytes.NewReader(data))
	return err
}

func getStorageObjectStream(provider model.StorageProvider, objectKey string, rangeHeader string) (storageObjectStream, error) {
	if provider.Type == model.StorageProviderTypeLocal {
		return getLocalObjectStream(objectKey, rangeHeader)
	}
	setting, err := storageSettingsForProvider(provider, true)
	if err != nil {
		return storageObjectStream{}, err
	}
	stream, err := storage.GetObjectRange(setting, objectKey, rangeHeader)
	if err != nil {
		return storageObjectStream{}, err
	}
	return storageObjectStreamFromStorage(stream), nil
}

func deleteStorageObjectData(provider model.StorageProvider, objectKey string) error {
	if provider.Type == model.StorageProviderTypeLocal {
		return deleteLocalObject(objectKey)
	}
	setting, err := storageSettingsForProvider(provider, true)
	if err != nil {
		return err
	}
	return storage.DeleteObject(setting, objectKey)
}

func measureStorageProvider(provider model.StorageProvider) (int64, error) {
	if provider.Type == model.StorageProviderTypeLocal {
		return measureLocalStorage()
	}
	setting, err := storageSettingsForProvider(provider, true)
	if err != nil {
		return 0, err
	}
	return storage.MeasureBucket(setting)
}

// storageProviderForResource 按写入时保存的 storage_locations 快照解析云资源 provider，不做 PublicURL 兜底。
func storageProviderForResource(resource model.Resource) (model.StorageProvider, error) {
	if resourceStoredLocally(resource.Provider) {
		return localDiskProvider(model.PrivateStorageSetting{}), nil
	}
	if provider, ok := providerFromLocationID(resource.StorageSettingID); ok {
		return provider, nil
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return model.StorageProvider{}, err
	}
	storageSetting := normalizePrivateStorageSetting(settings.Private.Storage)
	for _, provider := range storageSetting.Providers {
		if !storageProviderConfigured(provider) {
			continue
		}
		vendor := firstNonEmpty(provider.Vendor, provider.Type, provider.ID)
		if provider.ID != resource.Provider && !strings.EqualFold(vendor, resource.Provider) {
			continue
		}
		if resource.Endpoint != "" && provider.Endpoint != resource.Endpoint {
			continue
		}
		if resource.Bucket != "" && provider.Bucket != resource.Bucket {
			continue
		}
		return provider, nil
	}
	return model.StorageProvider{}, errors.New("资源存储位置不可用")
}

func currentPrivateStorageSetting() (model.PrivateStorageSetting, error) {
	settings, err := currentNormalizedSettings()
	if err != nil {
		return model.PrivateStorageSetting{}, err
	}
	return settings.Private.Storage, nil
}

func allowPrivateProxyEnabled(storageSetting model.PrivateStorageSetting) bool {
	return storageSetting.AllowPrivateProxy == nil || *storageSetting.AllowPrivateProxy
}

func extensionForContentType(contentType string) string {
	switch strings.ToLower(strings.Split(contentType, ";")[0]) {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/png":
		return ".png"
	default:
		return ".bin"
	}
}
