package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"

	"github.com/google/uuid"
)

// StorageConnectionTestResult 对象存储连接测试结果。
type StorageConnectionTestResult struct {
	OK           bool   `json:"ok"`
	Message      string `json:"message"`
	TestedAt     string `json:"testedAt"`
	TestedDigest string `json:"testedDigest"`
}

// TestAdminStorageProvider 使用当前或草稿配置执行写入/读取/删除探针。
func TestAdminStorageProvider(index int, providerInput *model.StorageProvider) (StorageConnectionTestResult, error) {
	provider, err := adminStorageProviderDraft(index, providerInput)
	if err != nil {
		return StorageConnectionTestResult{}, err
	}
	if provider.Type != model.StorageProviderTypeS3 {
		return StorageConnectionTestResult{}, errors.New("仅支持 S3 兼容对象存储连接测试")
	}
	if err := validateEnabledStorageDraft(provider); err != nil {
		return StorageConnectionTestResult{}, err
	}
	if err := testS3StorageProviderConnection(provider); err != nil {
		return StorageConnectionTestResult{OK: false, Message: err.Error()}, nil
	}
	checkedAt := now()
	digest := storageProviderTestDigest(provider)
	provider.TestedAt = checkedAt
	provider.TestedDigest = digest
	if err := persistStorageProviderConnectionTest(index, provider); err != nil {
		return StorageConnectionTestResult{}, err
	}
	return StorageConnectionTestResult{OK: true, Message: "连接测试通过", TestedAt: checkedAt, TestedDigest: digest}, nil
}

func persistStorageProviderConnectionTest(index int, provider model.StorageProvider) error {
	settings, err := repository.GetSettings()
	if err != nil {
		return err
	}
	settings = normalizeSettings(settings)
	storage := settings.Private.Storage
	savedStorage := storage
	provider = normalizeStorageProvider(provider)
	if index < 0 || index >= len(storage.Providers) {
		provider.Enabled = true
		if provider.ID == "" {
			provider.ID = uuid.NewString()
		}
		storage.Providers = []model.StorageProvider{provider}
	} else {
		provider.ID = storage.Providers[index].ID
		if provider.ID == "" {
			provider.ID = uuid.NewString()
		}
		provider.Enabled = true
		storage.Providers[index] = provider
	}
	storage.Providers = hardCutPrivateStorageProviders(storage.Providers)
	storage.LegacyProviders = archiveLegacyStorageProviders(savedStorage, storage)
	storage.Mode = storageEffectiveMode(storage)
	settings.Private.Storage = storage
	_, err = repository.SaveSettings(settings, now())
	return err
}

func adminStorageProviderDraft(index int, providerInput *model.StorageProvider) (model.StorageProvider, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.StorageProvider{}, err
	}
	settings = normalizeSettings(settings)
	storage := settings.Private.Storage
	if index < 0 || index >= len(storage.Providers) {
		if providerInput == nil {
			return model.StorageProvider{}, errors.New("对象存储配置不存在")
		}
		return normalizeStorageProvider(*providerInput), nil
	}
	provider := storage.Providers[index]
	if providerInput != nil {
		provider = normalizeStorageProvider(*providerInput)
		provider.SecretAccessKey = storage.Providers[index].SecretAccessKey
		if strings.TrimSpace(providerInput.SecretAccessKey) != "" {
			provider.SecretAccessKey = providerInput.SecretAccessKey
		}
	}
	return provider, nil
}

func testS3StorageProviderConnection(provider model.StorageProvider) error {
	provider = normalizeStorageProvider(provider)
	if strings.TrimSpace(provider.Endpoint) == "" || strings.TrimSpace(provider.Bucket) == "" {
		return errors.New("请填写 Endpoint 与 Bucket")
	}
	if strings.TrimSpace(provider.AccessKeyID) == "" || strings.TrimSpace(provider.SecretAccessKey) == "" {
		return errors.New("请填写 Access Key 与 Secret Key")
	}
	prefix := strings.Trim(strings.TrimSpace(provider.PathPrefix), "/")
	objectKey := path.Join(prefix, ".mfncanvas-connection-test", uuid.NewString())
	payload := []byte("mfncanvas-storage-connection-test")
	if err := putStorageObject(provider, objectKey, "text/plain", payload, ""); err != nil {
		return fmt.Errorf("上传探针失败：%w", err)
	}
	defer func() { _ = deleteStorageObjectData(provider, objectKey) }()

	stream, err := getS3ObjectStream(provider, objectKey, "")
	if err != nil {
		return fmt.Errorf("读取探针失败：%w", err)
	}
	defer stream.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(stream.Body, int64(len(payload))+1024))
	if readErr != nil {
		return fmt.Errorf("读取探针失败：%w", readErr)
	}
	if !bytes.Equal(body, payload) {
		return errors.New("读取内容与写入不一致，请检查 Endpoint、Region 与 Bucket 配置")
	}
	return nil
}