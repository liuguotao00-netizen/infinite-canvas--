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
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/database"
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
		mode = "server_s3"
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
	return storagerepository.NewStore(tx).SaveStorageSettingTx(tx, storagemodel.StorageSetting{
		ID: storagerepository.StorageSettingID, ValueJSON: string(raw), UpdatedAt: kernel.Now(),
	})
}

// resolveAdminStorageProviderDraft 解析测试/统计容量请求的目标配置：
// 1. 传入 providerInput 时，仅按非空稳定 ID 精确匹配已保存配置，严禁按数组下标兜底；
// 2. 仅当 Endpoint/Vendor/Type 未变更时允许继承留空的隐藏 SecretAccessKey/SessionToken；
// 3. 只有与已保存配置连接关键字段完全一致时 matchesSaved 才为 true，未保存草稿绝不允许写库。
func resolveAdminStorageProviderDraft(
	storageSetting storagedto.PrivateStorageSetting,
	index int,
	providerInput *storagedto.StorageProvider,
) (provider storagedto.StorageProvider, matchedSavedID string, matchesSaved bool, err error) {
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	if providerInput == nil {
		if index < 0 || index >= len(storageSetting.Providers) {
			return storagedto.StorageProvider{}, "", false, errors.New("对象存储配置不存在")
		}
		saved := storageSetting.Providers[index]
		return saved, saved.ID, true, nil
	}
	rawID := strings.TrimSpace(providerInput.ID)
	draft := NormalizeStorageProvider(*providerInput)
	saved, ok := findSavedStorageProviderByID(rawID, storageSetting.Providers)
	if !ok {
		if draft.ClearSessionToken {
			draft.SessionToken = ""
		}
		return draft, "", false, nil
	}
	applyInheritedStorageProviderSecrets(&draft, saved)
	if storageProviderConnectionEqual(draft, saved) {
		return draft, saved.ID, true, nil
	}
	return draft, "", false, nil
}

// TestAdminStorageProviderContext 沿请求 ctx 执行存储连接探针（不落库）并签发测试票据。
func (svc Service) TestAdminStorageProviderContext(ctx context.Context, index int, providerInput *storagedto.StorageProvider, host ...string) (StorageConnectionTestResult, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return StorageConnectionTestResult{}, err
	}
	provider, _, _, err := resolveAdminStorageProviderDraft(storageSetting, index, providerInput)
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

// MeasureAdminStorageProviderContext 沿请求 ctx 统计指定 provider 容量：
//   - 若传入未保存草稿，仅执行只读临时测算绝不写库；
//   - 若测算已保存 provider，通过行锁事务仅局部更新 CapacityBytes/CapacityCheckedAt/CapacityExceeded 三个观测字段，
//     不覆写其他字段、不丢 SessionToken、不自动禁用。
func (svc Service) MeasureAdminStorageProviderContext(ctx context.Context, index int, providerInput *storagedto.StorageProvider) (StorageCapacityResult, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return StorageCapacityResult{}, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	provider, matchedSavedID, matchesSaved, err := resolveAdminStorageProviderDraft(storageSetting, index, providerInput)
	if err != nil {
		return StorageCapacityResult{}, err
	}
	if err := ValidateEnabledStorageDraft(provider); err != nil {
		return StorageCapacityResult{}, err
	}
	bytes, err := svc.measureStorageProviderContext(ctx, provider)
	if err != nil {
		return StorageCapacityResult{}, err
	}
	checkedAt := kernel.Now()
	limit := storageSetting.CapacityLimitBytes
	if limit < 0 {
		limit = 0
	}
	overLimit := limit > 0 && bytes >= limit
	if !matchesSaved {
		return StorageCapacityResult{
			Bytes:        bytes,
			LimitBytes:   limit,
			OverLimit:    overLimit,
			CheckedAt:    checkedAt,
			ProviderName: provider.Name,
		}, nil
	}
	updatedLimit, updatedOverLimit, err := svc.updateProviderCapacityObservation(matchedSavedID, provider, bytes, checkedAt)
	if err != nil {
		return StorageCapacityResult{}, err
	}
	return StorageCapacityResult{
		Bytes:        bytes,
		LimitBytes:   updatedLimit,
		OverLimit:    updatedOverLimit,
		CheckedAt:    checkedAt,
		ProviderName: provider.Name,
	}, nil
}

// updateProviderCapacityObservation 在 FOR UPDATE 行锁事务内仅局部更新匹配 provider 的三个容量观测字段，
// 防止并发保存配置发生 Lost Update、丢失 SessionToken 或覆盖其他字段，且绝不自动禁用 provider。
func (svc Service) updateProviderCapacityObservation(
	providerID string,
	measuredProvider storagedto.StorageProvider,
	bytes int64,
	checkedAt string,
) (limit int64, overLimit bool, err error) {
	err = svc.store.Transaction(func(tx *gorm.DB) error {
		latest, found, loadErr := svc.loadStorageSettingsTx(tx, true)
		if loadErr != nil {
			return loadErr
		}
		limit = latest.CapacityLimitBytes
		if limit < 0 {
			limit = 0
		}
		overLimit = limit > 0 && bytes >= limit
		if !found {
			return nil
		}
		updated := false
		for i := range latest.Providers {
			if latest.Providers[i].ID != providerID {
				continue
			}
			// 若测算期间该 provider 连接已被管理员并发修改，放弃陈旧测算结果。
			if !storageProviderConnectionEqual(latest.Providers[i], measuredProvider) {
				return nil
			}
			latest.Providers[i].CapacityBytes = bytes
			latest.Providers[i].CapacityCheckedAt = checkedAt
			latest.Providers[i].CapacityExceeded = overLimit
			updated = true
			break
		}
		if !updated {
			return nil
		}
		return svc.saveStorageSettingsTx(tx, latest)
	})
	return limit, overLimit, err
}

// MeasureAllEnabledStorageProviders 统计全部启用 provider 容量并持久化，单个失败只记录日志。
func (svc Service) MeasureAllEnabledStorageProviders() {
	ctx, cancel := kernel.BoundedContext(5 * time.Minute)
	defer cancel()
	svc.MeasureAllEnabledStorageProvidersContext(ctx)
}

// MeasureAllEnabledStorageProvidersContext 按调度器 ctx 容量巡检，取消后尽快停止后续 provider 统计；
// 多实例部署下通过 PG 独占连接咨询锁互斥执行，避免多副本重复扫描对象存储桶；
// 每次测算在事务外完成后，通过行锁事务仅局部更新三个观测字段，绝不自动禁用 provider。
func (svc Service) MeasureAllEnabledStorageProvidersContext(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil || svc.store == nil {
		return
	}
	if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "storage-capacity", func(lockCtx context.Context) error {
		svc.measureAllEnabledStorageProvidersLocked(lockCtx)
		return nil
	}); err != nil && ctx.Err() == nil {
		slog.Warn(fmt.Sprintf("storage capacity advisory lock failed err=%v", err))
	}
}

func (svc Service) measureAllEnabledStorageProvidersLocked(ctx context.Context) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		slog.Warn(fmt.Sprintf("storage capacity settings load failed err=%v", err))
		return
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	for _, provider := range storageSetting.Providers {
		if ctx.Err() != nil {
			return
		}
		if !provider.Enabled || !StorageProviderConfigured(provider) {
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
		if _, _, saveErr := svc.updateProviderCapacityObservation(provider.ID, provider, bytes, kernel.Now()); saveErr != nil {
			slog.Warn(fmt.Sprintf("storage capacity settings save failed provider=%s err=%v", provider.Name, saveErr))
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
