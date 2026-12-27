package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
)

// loadStorageSettings 从 storage_settings 表读取并解密/归一化平台存储配置；无记录时返回默认本地模式。
func (svc Service) loadStorageSettings() (storagedto.PrivateStorageSetting, error) {
	setting, _, err := svc.loadStorageSettingsTx(svc.store, false)
	return setting, err
}

// loadStorageSettingsTx 在指定连接或事务上读取并解密/归一化平台存储配置；forUpdate=true 时加行锁防并发覆写。
func (svc Service) loadStorageSettingsTx(db *gorm.DB, forUpdate bool) (storagedto.PrivateStorageSetting, bool, error) {
	if db == nil {
		return storagedto.PrivateStorageSetting{}, false, errors.New("数据库连接未初始化")
	}
	store := storagerepository.NewStore(db)
	var (
		record storagemodel.StorageSetting
		found  bool
		err    error
	)
	if forUpdate {
		record, found, err = store.GetStorageSettingForUpdateTx(db)
	} else {
		record, found, err = store.GetStorageSetting()
	}
	if err != nil {
		return storagedto.PrivateStorageSetting{}, false, err
	}
	if !found {
		return NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{}), false, nil
	}
	var setting storagedto.PrivateStorageSetting
	if err := json.Unmarshal([]byte(record.ValueJSON), &setting); err != nil {
		return storagedto.PrivateStorageSetting{}, false, errors.New("存储配置格式损坏")
	}
	for i := range setting.Providers {
		setting.Providers[i] = DecryptStorageProviderSecrets(setting.Providers[i])
	}
	return NormalizePrivateStorageSetting(setting), true, nil
}

func (svc Service) runtimePolicy() (storagedto.RuntimePolicy, error) {
	return svc.runtimePolicyInTx(svc.store)
}

func (svc Service) runtimePolicyInTx(store *gorm.DB) (storagedto.RuntimePolicy, error) {
	if svc.deps.Settings == nil {
		return storagedto.RuntimePolicy{}, errors.New("运行时策略读取能力未配置")
	}
	if store == nil {
		store = svc.store
	}
	policy, err := svc.deps.Settings.LoadRuntimePolicy(store)
	if err != nil {
		return storagedto.RuntimePolicy{}, errors.New("读取运行时策略失败: " + err.Error())
	}
	return NormalizeRuntimePolicy(policy), nil
}

func localDiskProvider() storagedto.StorageProvider {
	return storagedto.StorageProvider{
		ID: LocalStorageProviderID, Name: "服务器本地", Vendor: storageVendorLocal,
		Type: storageProviderTypeLocal, Enabled: true, PathPrefix: storage.DefaultPathPrefix,
	}
}

func storageLocationDigest(provider storagedto.StorageProvider) string {
	provider = NormalizeStorageProvider(provider)
	payload := strings.Join([]string{
		kernel.FirstNonBlankRaw(provider.Vendor, provider.Type),
		provider.Endpoint, provider.Bucket, provider.Region,
		strconv.FormatBool(provider.PathStyle), provider.PathPrefix,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func storageLocationVendor(provider storagedto.StorageProvider) string {
	return kernel.FirstNonBlankRaw(provider.Vendor, provider.Type)
}

func (svc Service) upsertPlatformStorageLocationTx(tx *gorm.DB, provider storagedto.StorageProvider) (*storagemodel.StorageLocation, error) {
	if tx == nil {
		return nil, errors.New("数据库连接未初始化")
	}
	provider = NormalizeStorageProvider(provider)
	if provider.Type == storageProviderTypeLocal {
		return nil, nil
	}
	digest := storageLocationDigest(provider)
	vendor := storageLocationVendor(provider)
	store := storagerepository.NewStore(tx)
	location, err := store.StorageLocationByDigestTx(tx, "platform", "", vendor, digest)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	provider.TestTicket = ""
	encrypted, err := EncryptStorageProviderSecrets(provider)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(encrypted)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if location == nil {
		location = &storagemodel.StorageLocation{
			ID: kernel.PrefixedID("sloc"), Scope: "platform", OwnerID: "", Provider: vendor,
			LocationDigest: digest, ValueJSON: string(encoded), Active: true,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := store.CreateStorageLocationTx(tx, location); err != nil {
			return nil, err
		}
		return location, nil
	}
	location.ValueJSON = string(encoded)
	location.Active = true
	location.UpdatedAt = now
	if err := store.SaveStorageLocationTx(tx, location); err != nil {
		return nil, err
	}
	return location, nil
}

// providerFromLocationID 按 storage_locations 快照恢复 provider（解密凭据）；缺失/损坏返回 false。
func (svc Service) providerFromLocationID(id string) (storagedto.StorageProvider, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return storagedto.StorageProvider{}, false
	}
	location, err := storagerepository.NewStore(svc.store).GetStorageLocation(id)
	if err != nil || location == nil {
		return storagedto.StorageProvider{}, false
	}
	var provider storagedto.StorageProvider
	if err := json.Unmarshal([]byte(location.ValueJSON), &provider); err != nil {
		return storagedto.StorageProvider{}, false
	}
	provider = NormalizeStorageProvider(provider)
	if provider.SecretError == "" {
		provider = DecryptStorageProviderSecrets(provider)
	}
	return provider, StorageProviderConfigured(provider) || provider.Type == storageProviderTypeLocal
}

func (svc Service) syncPlatformStorageLocationTx(tx *gorm.DB, storageSetting storagedto.PrivateStorageSetting) error {
	for _, provider := range storageSetting.Providers {
		if !provider.Enabled || !StorageProviderConfigured(provider) {
			continue
		}
		if _, err := svc.upsertPlatformStorageLocationTx(tx, provider); err != nil {
			return err
		}
	}
	return nil
}

func (svc Service) storageRuntimePolicy() (storage.RuntimePolicy, error) {
	policy, err := svc.runtimePolicy()
	if err != nil {
		return storage.RuntimePolicy{}, err
	}
	storagePolicy := policy.Storage
	seconds := func(value int, fallback time.Duration) time.Duration {
		if value <= 0 {
			return fallback
		}
		return time.Duration(value) * time.Second
	}
	nonSeekableBytes := storagePolicy.NonSeekableBufferMB * 1024 * 1024
	if nonSeekableBytes <= 0 {
		nonSeekableBytes = 64 * 1024 * 1024
	}
	return storage.RuntimePolicy{
		Pool:                   svc.deps.OutboundPool,
		TransferTimeout:        seconds(storagePolicy.TransferTimeoutSeconds, 2*time.Minute),
		AccessURLTTL:           seconds(storagePolicy.AccessURLTTLSeconds, 4*time.Hour),
		ProviderAccessURLTTL:   seconds(storagePolicy.ProviderAccessURLTTLSeconds, 4*time.Hour),
		NonSeekableBufferBytes: nonSeekableBytes,
	}, nil
}

func (svc Service) settingsForProvider(provider storagedto.StorageProvider, allowPrivateProxy bool) (storage.Settings, error) {
	if provider.SecretError != "" {
		return storage.Settings{}, errors.New(provider.SecretError)
	}
	runtimePolicy, err := svc.storageRuntimePolicy()
	if err != nil {
		return storage.Settings{}, err
	}
	if provider.Type == storageProviderTypeLocal {
		return storage.NormalizeSettings(storage.Settings{Provider: storageVendorS3, AllowPrivateProxy: allowPrivateProxy, Runtime: runtimePolicy}), nil
	}
	return storage.SettingsFromProvider(storage.ProviderConfig{
		ID: provider.ID, Vendor: provider.Vendor, Type: provider.Type, Region: provider.Region,
		Endpoint: provider.Endpoint, Bucket: provider.Bucket, AccessKeyID: provider.AccessKeyID,
		AccessKeySecret: provider.SecretAccessKey, SessionToken: provider.SessionToken,
		PathStyle: provider.PathStyle, PathPrefix: provider.PathPrefix, S3Preset: provider.S3Preset,
	}, runtimePolicy, allowPrivateProxy), nil
}

func (svc Service) observeStorageOperation(provider storagedto.StorageProvider, operation string, err error) {
	if svc.deps.Metrics == nil || svc.deps.Metrics.StorageOperations == nil {
		return
	}
	result := "ok"
	if err != nil {
		result = "error"
	}
	svc.deps.Metrics.StorageOperations.WithLabelValues(storageLocationVendor(provider), operation, result).Inc()
}

// RefreshStorageJobBacklog 重新统计物理删除/本地补传队列积压并刷新指标。
func (svc Service) RefreshStorageJobBacklog() {
	if svc.deps.Metrics == nil || svc.deps.Metrics.StorageJobBacklog == nil {
		return
	}
	counts, err := storagerepository.NewStore(svc.store).StorageJobBacklogCounts()
	if err != nil {
		return
	}
	for kind, byStatus := range counts {
		for status, count := range byStatus {
			svc.deps.Metrics.StorageJobBacklog.WithLabelValues(kind, status).Set(float64(count))
		}
	}
}

func (svc Service) putStorageObjectStreamContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, contentType string, size int64, open func() (io.ReadCloser, error)) error {
	if provider.Type == storageProviderTypeLocal {
		err := PutLocalObjectStream(objectKey, open)
		svc.observeStorageOperation(provider, "put", err)
		return err
	}
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "put", err)
		return err
	}
	write := func() error {
		reader, openErr := open()
		if openErr != nil {
			return openErr
		}
		defer reader.Close()
		_, putErr := storage.PutObjectContext(kernel.EnsureContext(ctx), setting, objectKey, contentType, size, reader)
		return putErr
	}
	// 所有对象存储主写入与补传共享同一个 provider+bucket 维度的 storageBreaker，防止上游故障雪崩。
	if svc.deps.Runtime != nil {
		err = svc.deps.Runtime.Write(storageBreakerKey(provider), write)
	} else {
		err = write()
	}
	svc.observeStorageOperation(provider, "put", err)
	return err
}

func (svc Service) getStorageObjectStreamContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, rangeHeader string) (storage.ObjectStream, error) {
	if provider.Type == storageProviderTypeLocal {
		stream, err := GetLocalObjectStream(objectKey, rangeHeader)
		svc.observeStorageOperation(provider, "get", err)
		return stream, err
	}
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "get", err)
		return storage.ObjectStream{}, err
	}
	stream, err := storage.GetObjectRangeContext(kernel.EnsureContext(ctx), setting, objectKey, rangeHeader)
	svc.observeStorageOperation(provider, "get", err)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if stream == nil {
		return storage.ObjectStream{}, nil
	}
	return *stream, nil
}

func (svc Service) headStorageObjectContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, rangeHeader string) (storage.ObjectStream, error) {
	if provider.Type == storageProviderTypeLocal {
		stream, err := HeadLocalObject(objectKey, rangeHeader)
		svc.observeStorageOperation(provider, "head", err)
		return stream, err
	}
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "head", err)
		return storage.ObjectStream{}, err
	}
	stream, err := storage.HeadObjectContext(kernel.EnsureContext(ctx), setting, objectKey, rangeHeader)
	svc.observeStorageOperation(provider, "head", err)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if stream == nil {
		return storage.ObjectStream{}, nil
	}
	return *stream, nil
}

func (svc Service) deleteStorageObjectDataContext(ctx context.Context, provider storagedto.StorageProvider, objectKey string) error {
	if provider.Type == storageProviderTypeLocal {
		err := DeleteLocalObject(objectKey)
		svc.observeStorageOperation(provider, "delete", err)
		return err
	}
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "delete", err)
		return err
	}
	err = storage.DeleteObjectContext(kernel.EnsureContext(ctx), setting, objectKey)
	svc.observeStorageOperation(provider, "delete", err)
	return err
}

func (svc Service) createMultipartUploadContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, contentType string) (string, error) {
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "multipart_create", err)
		return "", err
	}
	var uploadID string
	op := func() error {
		var opErr error
		uploadID, opErr = storage.CreateMultipartUploadContext(kernel.EnsureContext(ctx), setting, objectKey, contentType)
		return opErr
	}
	if svc.deps.Runtime != nil {
		err = svc.deps.Runtime.Write(storageBreakerKey(provider), op)
	} else {
		err = op()
	}
	svc.observeStorageOperation(provider, "multipart_create", err)
	return uploadID, err
}

func (svc Service) uploadMultipartPartContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error) {
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "multipart_part", err)
		return "", err
	}
	var etag string
	op := func() error {
		var opErr error
		etag, opErr = storage.UploadPartContext(kernel.EnsureContext(ctx), setting, objectKey, uploadID, partNumber, size, body)
		return opErr
	}
	if svc.deps.Runtime != nil {
		err = svc.deps.Runtime.Write(storageBreakerKey(provider), op)
	} else {
		err = op()
	}
	svc.observeStorageOperation(provider, "multipart_part", err)
	return etag, err
}

func (svc Service) completeMultipartUploadContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, uploadID string, parts []storage.MultipartPart) (string, error) {
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "multipart_complete", err)
		return "", err
	}
	var etag string
	op := func() error {
		var opErr error
		etag, opErr = storage.CompleteMultipartUploadContext(kernel.EnsureContext(ctx), setting, objectKey, uploadID, parts)
		return opErr
	}
	if svc.deps.Runtime != nil {
		err = svc.deps.Runtime.Write(storageBreakerKey(provider), op)
	} else {
		err = op()
	}
	svc.observeStorageOperation(provider, "multipart_complete", err)
	return etag, err
}

func (svc Service) abortMultipartUploadContext(ctx context.Context, provider storagedto.StorageProvider, objectKey, uploadID string) error {
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "multipart_abort", err)
		return err
	}
	err = storage.AbortMultipartUploadContext(kernel.EnsureContext(ctx), setting, objectKey, uploadID)
	svc.observeStorageOperation(provider, "multipart_abort", err)
	return err
}

func (svc Service) measureStorageProviderContext(ctx context.Context, provider storagedto.StorageProvider) (int64, error) {
	if provider.Type == storageProviderTypeLocal {
		bytes, err := MeasureLocalStorage()
		svc.observeStorageOperation(provider, "measure", err)
		return bytes, err
	}
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		svc.observeStorageOperation(provider, "measure", err)
		return 0, err
	}
	bytes, err := storage.MeasureBucketContext(kernel.EnsureContext(ctx), setting)
	svc.observeStorageOperation(provider, "measure", err)
	return bytes, err
}

// providerForResource 只按写入时快照的 storage_location 解析云 provider，不做字段模糊回退。
func (svc Service) providerForResource(resource storagedto.Resource) (storagedto.StorageProvider, error) {
	if ResourceStoredLocally(resource.Provider) {
		return localDiskProvider(), nil
	}
	provider, ok := svc.providerFromLocationID(resource.StorageSettingID)
	if !ok {
		return storagedto.StorageProvider{}, errors.New("资源存储位置不可用")
	}
	return provider, nil
}

func (svc Service) publicResourceBaseURL() (*url.URL, error) {
	raw := ""
	if settings, err := svc.loadStorageSettings(); err == nil {
		raw = strings.TrimSpace(settings.ServerPublicBaseURL)
	}
	if raw == "" {
		raw = strings.TrimSpace(config.Cfg.PublicBaseURL)
	}
	if raw == "" {
		return nil, errors.New("服务器本地存储尚未配置服务器访问地址，请设置 PUBLIC_BASE_URL 或在存储设置中配置站点根地址")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("服务器访问地址无效")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed, nil
}

func allowPrivateProxyEnabled(storageSetting storagedto.PrivateStorageSetting) bool {
	return storageSetting.AllowPrivateProxy != nil && *storageSetting.AllowPrivateProxy
}

// SyncPlatformStorageLocationsTx 在调用方事务内同步平台 storage_locations 快照（供 settings 保存存储配置复用）。
func SyncPlatformStorageLocationsTx(tx *gorm.DB, storageSetting storagedto.PrivateStorageSetting) error {
	return Service{store: tx}.syncPlatformStorageLocationTx(tx, storageSetting)
}
