package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"gorm.io/gorm"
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

// CurrentUserStorageUsage 返回当前登录用户的分层存储占用（硬切，无顶层 quotaBytes）。
func CurrentUserStorageUsage(ctx context.Context) (map[string]any, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	now := time.Now()
	fileUsage, err := ComputeAccountFileStorageUsage(user.ID, now, true)
	if err != nil {
		return nil, err
	}
	storeStorageStatus(user.ID, *fileUsage)
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	settings = normalizeSettings(settings)
	policy := normalizeRuntimePolicy(settings.Private.Runtime)
	day := now.UTC().Format("2006-01-02")
	dailyUsed, err := repository.GetDailyUploadBytes(user.ID, day)
	if err != nil {
		return nil, err
	}
	file := map[string]any{
		"used": fileUsage.UsedBytes, "base": fileUsage.BaseBytes, "granted": fileUsage.GrantedBytes,
		"total": fileUsage.TotalBytes, "unlimited": fileUsage.Unlimited, "overLimit": fileUsage.OverLimit,
		"readOnly": fileUsage.ReadOnly,
	}
	if fileUsage.OverLimitSince != nil {
		file["overLimitSince"] = fileUsage.OverLimitSince.UTC().Format(time.RFC3339)
	}
	if fileUsage.ReadOnlyAt != nil {
		file["readOnlyAt"] = fileUsage.ReadOnlyAt.UTC().Format(time.RFC3339)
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
	return map[string]any{
		"file": file,
		"daily": map[string]any{"used": dailyUsed, "limit": megabytes(policy.Resource.DailyUploadMB)},
		"structured": map[string]any{
			"used": canvasBytes + assetBytes, "limit": megabytes(policy.Resource.StructuredDataMB),
			"canvasCount": canvasCount, "canvasLimit": policy.Resource.CanvasCount,
			"assetCount": assetCount, "assetLimit": policy.Resource.AssetCount,
		},
		"task": map[string]any{
			"bytes": taskBytes, "bytesLimit": gigabytes(policy.Resource.TaskDataGB),
			"count": taskCount, "countLimit": policy.Resource.TaskCount,
		},
		"membership": map[string]any{
			"active": membership.MembershipEndsAt != "", "baseGroup": firstNonEmpty(fullUser.UserGroup, model.DefaultUserGroupCode),
			"effectiveGroup": membership.Code, "endsAt": membership.MembershipEndsAt,
			"badgeLabel": membership.BadgeLabel, "badgeStyle": membership.BadgeStyle,
		},
		"credits": repository.CreditAccountPublic(account),
		"recycleBinRetentionDays": policy.Resource.RecycleBinRetentionDays,
	}, nil
}

// AdminListStorageObjects 管理端分页列出资源（硬切：resources 表）。
func AdminListStorageObjects(query model.Query) (map[string]any, error) {
	if raw := strings.TrimSpace(query.UserID); raw != "" {
		ids, err := resolveAdminStorageUserIDs(raw)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return map[string]any{"items": []any{}, "total": 0, "bytes": 0}, nil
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
		return nil, err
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
		return nil, err
	}
	sumUserID := query.UserID
	if sumUserID == "" && len(query.UserIDs) == 1 {
		sumUserID = query.UserIDs[0]
	}
	bytes, err := repository.SumResourceBytesByUser(sumUserID)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		provider := row.Provider
		if strings.TrimSpace(provider) == "" {
			provider = "local"
		}
		userName := row.UserID
		if user, ok := users[row.UserID]; ok {
			userName = adminResourceDisplayName(user)
		}
		items = append(items, map[string]any{
			"id":         row.ID,
			"providerId": provider,
			"provider":   provider,
			"vendor":     provider,
			"endpoint":   row.Endpoint,
			"bucket":     row.Bucket,
			"objectKey":  row.ObjectKey,
			"kind":       row.Kind,
			"status":     row.Status,
			"publicUrl":  row.PublicURL,
			"fileUrl":    ResourceFileURL(row.ID),
			"mimeType":   row.MimeType,
			"bytes":      row.Size,
			"size":       row.Size,
			"width":      row.Width,
			"height":     row.Height,
			"durationMs": row.DurationMs,
			"createdBy":  row.UserID,
			"userId":     row.UserID,
			"userName":   userName,
			"createdAt":  row.CreatedAt,
		})
	}
	return map[string]any{"items": items, "total": total, "bytes": bytes}, nil
}

func AdminStorageStats() (map[string]any, error) {
	summary, err := repository.ResourceStorageSummaryStats()
	if err != nil {
		return nil, err
	}
	byKind, err := repository.ResourceKindStats()
	if err != nil {
		return nil, err
	}
	byProvider, err := repository.ResourceProviderStats()
	if err != nil {
		return nil, err
	}
	offload, err := repository.OffloadJobSummary()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"objectCount":    summary.ObjectCount,
		"resourceCount":  summary.ResourceCount,
		"readyCount":     summary.ReadyCount,
		"bytes":          summary.Bytes,
		"logicalBytes":   summary.LogicalBytes,
		"physicalBytes":  summary.PhysicalBytes,
		"localBytes":     summary.LocalBytes,
		"remoteBytes":    summary.RemoteBytes,
		"byKind":         byKind,
		"byProvider":     byProvider,
		"offload":        offload,
	}, nil
}

func AdminDeleteStorageObjects(ids []string) (map[string]any, error) {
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
		return nil, errors.New("单次最多删除 100 条资源")
	}
	var result map[string]any
	err := withStorageQuota(func() error {
		deleted := []string{}
		blocked := []map[string]any{}
		toDelete := make([]model.Resource, 0, len(unique))
		for _, id := range unique {
			resource, getErr := repository.GetResource(id)
			if getErr != nil {
				if errors.Is(getErr, gorm.ErrRecordNotFound) {
					deleted = append(deleted, id)
					continue
				}
				blocked = append(blocked, map[string]any{"id": id, "reason": getErr.Error(), "references": []any{}})
				continue
			}
			refs, refErr := repository.ListStorageObjectReferences(id)
			if refErr != nil {
				blocked = append(blocked, map[string]any{"id": id, "reason": refErr.Error(), "references": []any{}})
				continue
			}
			if len(refs) > 0 {
				refItems := make([]map[string]any, 0, len(refs))
				for _, ref := range refs {
					refItems = append(refItems, map[string]any{"kind": ref.Kind, "id": ref.ID, "title": ref.Title})
				}
				blocked = append(blocked, map[string]any{
					"id":         id,
					"reason":     "资源仍被引用，无法删除",
					"references": refItems,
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
		result = map[string]any{"deleted": deleted, "blocked": blocked}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func deleteResourceBytes(resource model.Resource) error {
	if resource.PlaybackObjectKey != "" {
		_ = deleteLocalPlaybackObject(resource.PlaybackObjectKey)
	}
	if strings.EqualFold(resource.Provider, "local") || resource.Provider == "" || resource.Provider == localStorageProviderID || resource.Provider == model.StorageProviderTypeLocal {
		return deleteLocalObject(resource.ObjectKey)
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return err
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	for _, provider := range storage.Providers {
		vendor := firstNonEmpty(provider.Vendor, provider.Type, provider.ID)
		if !strings.EqualFold(vendor, resource.Provider) && !strings.EqualFold(provider.ID, resource.Provider) {
			continue
		}
		return deleteStorageObjectData(provider, resource.ObjectKey)
	}
	// 找不到匹配 provider 时仍尝试本机兜底路径，避免卡死删除。
	_ = deleteLocalObject(resource.ObjectKey)
	return nil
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
	if _, err := repository.SaveSettings(settings, now()); err != nil {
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
		if _, err := repository.SaveSettings(settings, now()); err != nil {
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

func httpStorageObjectStream(response *http.Response, acceptRanges bool) storageObjectStream {
	return storageObjectStream{
		Body: response.Body, StatusCode: response.StatusCode, ContentLength: response.ContentLength,
		ContentRange: response.Header.Get("Content-Range"), AcceptRanges: acceptRanges,
	}
}

func storageDownloadStatus(status int) bool {
	return status >= 200 && status < 300 || status == http.StatusRequestedRangeNotSatisfiable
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

// selectStorageProvider 返回当前唯一已测通的启用对象存储；否则本机盘。
func selectStorageProvider(storage model.PrivateStorageSetting) (model.StorageProvider, error) {
	for _, provider := range storage.Providers {
		if !provider.Enabled || !storageProviderConfigured(provider) {
			continue
		}
		if provider.CapacityExceeded {
			return model.StorageProvider{}, safeMessageError{message: "对象存储已达到容量上限"}
		}
		if !storageProviderTestMatches(provider) {
			return model.StorageProvider{}, safeMessageError{message: "对象存储尚未通过连接测试"}
		}
		return provider, nil
	}
	return localDiskProvider(storage), nil
}

func storageProviderConfigured(provider model.StorageProvider) bool {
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

func putStorageObject(provider model.StorageProvider, objectKey string, contentType string, data []byte, payloadHash string) error {
	switch provider.Type {
	case model.StorageProviderTypeS3:
		return putS3Object(provider, objectKey, contentType, data, payloadHash)
	case model.StorageProviderTypeLocal:
		return putLocalObject(objectKey, data)
	default:
		return errors.New("存储类型不支持")
	}
}

func deleteStorageObjectData(provider model.StorageProvider, objectKey string) error {
	switch provider.Type {
	case model.StorageProviderTypeS3:
		return deleteS3Object(provider, objectKey)
	case model.StorageProviderTypeLocal:
		return deleteLocalObject(objectKey)
	default:
		return errors.New("存储类型不支持")
	}
}

func measureStorageProvider(provider model.StorageProvider) (int64, error) {
	switch provider.Type {
	case model.StorageProviderTypeS3:
		return measureS3Provider(provider)
	case model.StorageProviderTypeLocal:
		return measureLocalStorage()
	default:
		return 0, errors.New("存储类型不支持")
	}
}

// putS3Object 上传对象到 S3 兼容存储。
func putS3Object(provider model.StorageProvider, objectKey string, contentType string, data []byte, payloadHash string) error {
	request, err := newS3Request(http.MethodPut, provider, objectKey, bytes.NewReader(data), int64(len(data)), payloadHash)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", contentType)
	response, err := SafeProxyHTTPClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("对象存储上传失败: %s %s", response.Status, string(body))
	}
	return nil
}

// getS3ObjectStream 从 S3 兼容存储流式读取对象。
func getS3ObjectStream(provider model.StorageProvider, objectKey string, rangeHeader string) (storageObjectStream, error) {
	request, err := newS3Request(http.MethodGet, provider, objectKey, nil, 0)
	if err != nil {
		return storageObjectStream{}, err
	}
	if strings.TrimSpace(rangeHeader) != "" {
		request.Header.Set("Range", rangeHeader)
	}
	response, err := SafeProxyHTTPClient().Do(request)
	if err != nil {
		return storageObjectStream{}, err
	}
	if !storageDownloadStatus(response.StatusCode) {
		_ = response.Body.Close()
		return storageObjectStream{}, fmt.Errorf("对象读取失败: %s", response.Status)
	}
	return httpStorageObjectStream(response, true), nil
}

// deleteS3Object 从 S3 兼容存储删除对象。
func deleteS3Object(provider model.StorageProvider, objectKey string) error {
	request, err := newS3Request(http.MethodDelete, provider, objectKey, nil, 0)
	if err != nil {
		return err
	}
	response, err := SafeProxyHTTPClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("对象存储删除失败: %s %s", response.Status, string(body))
	}
	return nil
}

// measureS3Provider 统计 S3 存储桶的总容量。
func measureS3Provider(provider model.StorageProvider) (int64, error) {
	if provider.Endpoint == "" || provider.Bucket == "" || provider.AccessKeyID == "" || provider.SecretAccessKey == "" {
		return 0, errors.New("对象存储配置不完整")
	}
	var total int64
	var token string
	for {
		query := url.Values{}
		query.Set("list-type", "2")
		if token != "" {
			query.Set("continuation-token", token)
		}
		request, err := newS3RequestWithQuery(http.MethodGet, provider, "", query, nil, 0)
		if err != nil {
			return 0, err
		}
		response, err := SafeProxyHTTPClient().Do(request)
		if err != nil {
			return 0, err
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 32*1024*1024))
		_ = response.Body.Close()
		if readErr != nil {
			return 0, readErr
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return 0, fmt.Errorf("对象存储容量统计失败: %s %s", response.Status, string(body))
		}
		var result listBucketResult
		if err := xml.Unmarshal(body, &result); err != nil {
			return 0, err
		}
		for _, item := range result.Contents {
			total += item.Size
		}
		if !result.IsTruncated || strings.TrimSpace(result.NextContinuationToken) == "" {
			return total, nil
		}
		token = result.NextContinuationToken
	}
}

func newS3Request(method string, provider model.StorageProvider, objectKey string, body io.Reader, contentLength int64, payloadHashes ...string) (*http.Request, error) {
	return newS3RequestWithQuery(method, provider, objectKey, nil, body, contentLength, payloadHashes...)
}

func newS3RequestWithQuery(method string, provider model.StorageProvider, objectKey string, query url.Values, body io.Reader, contentLength int64, payloadHashes ...string) (*http.Request, error) {
	endpoint, err := url.Parse(strings.TrimRight(provider.Endpoint, "/"))
	if err != nil {
		return nil, err
	}
	escapedKey := strings.TrimLeft(objectKey, "/")
	basePath := strings.TrimRight(endpoint.Path, "/")
	pathStyle := provider.PathStyle || !provider.BucketInHost
	if !pathStyle {
		endpoint.Host = provider.Bucket + "." + endpoint.Host
		endpoint.Path = basePath + "/" + escapedKey
	} else {
		endpoint.Path = basePath + "/" + provider.Bucket + "/" + escapedKey
	}
	endpoint.RawPath = strings.ReplaceAll(strings.ReplaceAll(url.QueryEscape(endpoint.Path), "+", "%20"), "%2F", "/")
	if query != nil {
		endpoint.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
	}
	request, err := http.NewRequest(method, endpoint.String(), body)
	if err != nil {
		return nil, err
	}
	if contentLength > 0 {
		request.ContentLength = contentLength
	}
	payloadHash := "UNSIGNED-PAYLOAD"
	if len(payloadHashes) > 0 {
		payloadHash = payloadHashes[0]
	}
	signS3Request(request, provider, payloadHash)
	return request, nil
}

func signS3Request(request *http.Request, provider model.StorageProvider, payloadHash string) {
	nowTime := time.Now().UTC()
	amzDate := nowTime.Format("20060102T150405Z")
	dateStamp := nowTime.Format("20060102")
	region := provider.Region
	if region == "" {
		region = "auto"
	}
	request.Header.Set("Host", request.URL.Host)
	request.Header.Set("X-Amz-Date", amzDate)
	request.Header.Set("X-Amz-Content-Sha256", payloadHash)
	canonicalHeaders := "host:" + request.URL.Host + "\n" + "x-amz-content-sha256:" + payloadHash + "\n" + "x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	if token := strings.TrimSpace(provider.SessionToken); token != "" {
		request.Header.Set("X-Amz-Security-Token", token)
		canonicalHeaders += "x-amz-security-token:" + token + "\n"
		signedHeaders += ";x-amz-security-token"
	}
	canonicalURI := request.URL.EscapedPath()
	canonicalRequest := request.Method + "\n" + canonicalURI + "\n" + request.URL.RawQuery + "\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHash
	scope := dateStamp + "/" + region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))
	signature := hex.EncodeToString(hmacSHA256(signingKey(provider.SecretAccessKey, dateStamp, region), []byte(stringToSign)))
	request.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+provider.AccessKeyID+"/"+scope+", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func signingKey(secret string, dateStamp string, region string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	return hmacSHA256(kService, []byte("aws4_request"))
}

func hmacSHA256(key []byte, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func objectURL(provider model.StorageProvider, objectKey string) string {
	if provider.PublicBaseURL == "" {
		return ""
	}
	return strings.TrimRight(provider.PublicBaseURL, "/") + "/" + strings.TrimLeft(objectKey, "/")
}

func findStorageProviderForObject(object model.StorageObject, providers []model.StorageProvider) (model.StorageProvider, bool) {
	if provider, ok := providerFromLocationID(object.LocationID); ok {
		return provider, true
	}
	for _, provider := range providers {
		if object.ProviderID != "" && provider.ID == object.ProviderID {
			return provider, true
		}
		if object.Bucket != "" && provider.Bucket == object.Bucket {
			if object.PublicURL == "" || provider.PublicBaseURL == "" || strings.HasPrefix(object.PublicURL, strings.TrimRight(provider.PublicBaseURL, "/")+"/") {
				return provider, true
			}
		}
	}
	if object.ProviderID == localStorageProviderID {
		return model.StorageProvider{ID: localStorageProviderID, Type: model.StorageProviderTypeLocal, Enabled: true}, true
	}
	return model.StorageProvider{}, false
}

type listBucketResult struct {
	XMLName               xml.Name `xml:"ListBucketResult"`
	IsTruncated           bool     `xml:"IsTruncated"`
	NextContinuationToken string   `xml:"NextContinuationToken"`
	Contents              []struct {
		Size int64 `xml:"Size"`
	} `xml:"Contents"`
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
