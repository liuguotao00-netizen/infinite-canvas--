package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
)

// PublicStorageConfig 返回公开存储配置与运行时 Agent 历史容量。
func (svc Service) PublicStorageConfig() (storagedto.PublicStorageConfig, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return storagedto.PublicStorageConfig{}, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	mode := "server_local"
	if HasAdminStorageProvider(storageSetting) {
		mode = "server_sqlite_s3"
	}
	runtimePolicy, err := svc.runtimePolicy()
	if err != nil {
		return storagedto.PublicStorageConfig{}, err
	}
	return storagedto.PublicStorageConfig{
		Mode:           mode,
		AgentHistoryMB: runtimePolicy.Resource.AgentHistoryMB,
	}, nil
}

// HasActiveCloudStorage 判断当前请求是否有可用的系统存储（登录且非访客）。
func (svc Service) HasActiveCloudStorage(ctx context.Context) (bool, error) {
	if _, err := svc.loadStorageSettings(); err != nil {
		return false, err
	}
	if svc.deps.Users == nil {
		return false, nil
	}
	actor, ok := svc.deps.Users.UserFromContext(ctx)
	if !ok || actor.ID == "" || actor.Role == storageRoleGuest {
		return false, nil
	}
	return actor.Role != storageRoleGuest, nil
}

func (svc Service) saveStorageSettings(storageSetting storagedto.PrivateStorageSetting) error {
	return svc.store.Transaction(func(tx *gorm.DB) error {
		return svc.saveStorageSettingsTx(tx, storageSetting)
	})
}

// saveStorageSettingsTx 在事务内加密并持久化 storage_settings 单行配置。
func (svc Service) saveStorageSettingsTx(tx *gorm.DB, storageSetting storagedto.PrivateStorageSetting) error {
	encrypted, err := EncryptPrivateStorageSetting(storageSetting)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(encrypted)
	if err != nil {
		return err
	}
	return storagerepository.NewStore(tx).SaveStorageSettingTx(tx, storagedto.StorageSetting{
		ID: storagerepository.StorageSettingID, ValueJSON: string(raw), UpdatedAt: kernel.Now(),
	})
}

func (svc Service) adminStorageProviderDraft(index int, providerInput *storagedto.StorageProvider) (storagedto.StorageProvider, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return storagedto.StorageProvider{}, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	if index < 0 || index >= len(storageSetting.Providers) {
		if providerInput == nil {
			return storagedto.StorageProvider{}, errors.New("对象存储配置不存在")
		}
		return NormalizeStorageProvider(*providerInput), nil
	}
	provider := storageSetting.Providers[index]
	if providerInput != nil {
		saved := storageSetting.Providers[index]
		provider = NormalizeStorageProvider(*providerInput)
		if strings.TrimSpace(provider.SecretAccessKey) == "" {
			provider.SecretAccessKey = saved.SecretAccessKey
		}
		if strings.TrimSpace(provider.SessionToken) == "" {
			provider.SessionToken = saved.SessionToken
		}
	}
	return provider, nil
}

// TestAdminStorageProviderContext 沿请求 ctx 执行存储连接探针（不落库）并签发测试票据。
func (svc Service) TestAdminStorageProviderContext(ctx context.Context, index int, providerInput *storagedto.StorageProvider, host ...string) (StorageConnectionTestResult, error) {
	provider, err := svc.adminStorageProviderDraft(index, providerInput)
	if err != nil {
		return StorageConnectionTestResult{}, err
	}
	if err := ValidateEnabledStorageDraft(provider); err != nil {
		return StorageConnectionTestResult{}, err
	}
	if err := svc.testStorageProviderConnectionContext(ctx, provider); err != nil {
		return StorageConnectionTestResult{OK: false, Message: err.Error()}, nil
	}
	checkedAt := time.Now().UTC()
	ticketHost := "platform"
	if len(host) > 0 && strings.TrimSpace(host[0]) != "" {
		ticketHost = host[0]
	}
	ticket := IssueStorageTestTicket(provider, ticketHost, checkedAt)
	return StorageConnectionTestResult{OK: true, Message: "连接测试通过", TestTicket: ticket}, nil
}

func (svc Service) testStorageProviderConnectionContext(ctx context.Context, provider storagedto.StorageProvider) error {
	provider = NormalizeStorageProvider(provider)
	if provider.Type != storageProviderTypeS3 {
		return errors.New("仅支持对象存储连接测试")
	}
	prefix := strings.Trim(strings.TrimSpace(provider.PathPrefix), "/")
	objectKey := path.Join(prefix, ".mfncanvas-tests", uuid.NewString())
	payload := []byte("mfncanvas-storage-connection-test")
	setting, err := svc.settingsForProvider(provider, true)
	if err != nil {
		return err
	}
	serviceName := setting.ServiceName()
	if _, err := storage.PutObjectContext(ctx, setting, objectKey, "text/plain", int64(len(payload)), bytes.NewReader(payload)); err != nil {
		return errors.New("写入测试失败：" + storage.DescribeStorageError(err, serviceName))
	}
	defer func() { _ = storage.DeleteObjectContext(ctx, setting, objectKey) }()
	stream, err := storage.GetObjectRangeContext(ctx, setting, objectKey, "bytes=0-3")
	if err != nil {
		return errors.New("读取测试失败：" + storage.DescribeStorageError(err, serviceName))
	}
	defer stream.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(stream.Body, int64(len(payload))+1024))
	if readErr != nil {
		return errors.New("读取测试失败：" + storage.DescribeStorageError(readErr, serviceName))
	}
	if stream.StatusCode == http.StatusPartialContent {
		if !bytes.Equal(body, payload[:minInt(len(payload), 4)]) {
			return errors.New("Range 读取返回内容与写入不一致（HTTP 206），请检查 Endpoint、Region 与 Bucket 配置")
		}
		return nil
	}
	if !bytes.Equal(body, payload) {
		return errors.New("读取内容与写入不一致（服务端未按 Range 返回 206），请检查 Endpoint、Region 与 Bucket 配置")
	}
	return nil
}

// MeasureAdminStorageProviderContext 沿请求 ctx 统计指定 provider 容量并回写 capacity 字段。
func (svc Service) MeasureAdminStorageProviderContext(ctx context.Context, index int, providerInput *storagedto.StorageProvider) (StorageCapacityResult, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return StorageCapacityResult{}, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	if index < 0 || index >= len(storageSetting.Providers) {
		return StorageCapacityResult{}, errors.New("对象存储配置不存在")
	}
	provider := storageSetting.Providers[index]
	if providerInput != nil {
		provider = NormalizeStorageProvider(*providerInput)
		provider.SecretAccessKey = storageSetting.Providers[index].SecretAccessKey
		if strings.TrimSpace(providerInput.SecretAccessKey) != "" {
			provider.SecretAccessKey = providerInput.SecretAccessKey
		}
	}
	bytes, err := svc.measureStorageProviderContext(ctx, provider)
	if err != nil {
		return StorageCapacityResult{}, err
	}
	checkedAt := kernel.Now()
	limit := storageSetting.CapacityLimitBytes
	if limit <= 0 {
		limit = DefaultStorageCapacityLimitBytes
	}
	provider.CapacityBytes = bytes
	provider.CapacityCheckedAt = checkedAt
	provider.CapacityExceeded = bytes >= limit
	if provider.CapacityExceeded {
		provider.Enabled = false
	}
	storageSetting.Providers[index] = provider
	if err := svc.saveStorageSettings(storageSetting); err != nil {
		return StorageCapacityResult{}, err
	}
	return StorageCapacityResult{Bytes: bytes, LimitBytes: limit, OverLimit: provider.CapacityExceeded, CheckedAt: checkedAt, ProviderName: provider.Name}, nil
}

// MeasureAllEnabledStorageProviders 统计全部启用 provider 容量并持久化，单个失败只记录日志。
func (svc Service) MeasureAllEnabledStorageProviders() {
	ctx, cancel := kernel.BoundedContext(5 * time.Minute)
	defer cancel()
	svc.MeasureAllEnabledStorageProvidersContext(ctx)
}

// MeasureAllEnabledStorageProvidersContext 按调度器 ctx 容量巡检，取消后尽快停止后续 provider 统计。
func (svc Service) MeasureAllEnabledStorageProvidersContext(ctx context.Context) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		slog.Warn(fmt.Sprintf("storage capacity settings load failed err=%v", err))
		return
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	changed := false
	for i, provider := range storageSetting.Providers {
		if ctx.Err() != nil {
			return
		}
		if !provider.Enabled {
			continue
		}
		bytes, err := svc.measureStorageProviderContext(ctx, provider)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn(fmt.Sprintf("storage capacity measure failed provider=%s err=%v", provider.Name, err))
			continue
		}
		provider.CapacityBytes = bytes
		provider.CapacityCheckedAt = kernel.Now()
		provider.CapacityExceeded = bytes >= storageSetting.CapacityLimitBytes
		if provider.CapacityExceeded {
			provider.Enabled = false
		}
		storageSetting.Providers[i] = provider
		changed = true
	}
	if changed {
		if err := svc.saveStorageSettings(storageSetting); err != nil {
			slog.Warn(fmt.Sprintf("storage capacity settings save failed err=%v", err))
		}
	}
}

// CapacitySchedule 返回容量巡检 cron；关闭时返回空串。
func (svc Service) CapacitySchedule() (string, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return "", err
	}
	c := NormalizePrivateStorageSetting(storageSetting).CapacityCheck
	if c.Enabled == nil || !*c.Enabled {
		return "", nil
	}
	return c.Cron, nil
}
