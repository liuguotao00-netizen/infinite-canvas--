package service

import (
	"bytes"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"

	"mfncanvas/internal/model"
	"mfncanvas/internal/storage"

	"github.com/google/uuid"
)

// StorageConnectionTestResult 对象存储连接测试结果。
type StorageConnectionTestResult struct {
	OK           bool   `json:"ok"`
	Message      string `json:"message"`
	TestedAt     string `json:"testedAt"`
	TestedDigest string `json:"testedDigest"`
}

var (
	storageTestMu      sync.Mutex
	activeStorageTests = map[string]bool{}
)

// TestAdminStorageProvider 只使用草稿配置测试连接，不保存配置、不自动启用 provider。
func TestAdminStorageProvider(index int, providerInput *model.StorageProvider) (StorageConnectionTestResult, error) {
	provider, err := adminStorageProviderDraft(index, providerInput)
	if err != nil {
		return StorageConnectionTestResult{}, err
	}
	if err := validateEnabledStorageDraft(provider); err != nil {
		return StorageConnectionTestResult{}, err
	}
	const testKey = "platform"
	storageTestMu.Lock()
	if activeStorageTests[testKey] {
		storageTestMu.Unlock()
		return StorageConnectionTestResult{}, safeMessageError{message: "对象存储连接测试正在进行"}
	}
	activeStorageTests[testKey] = true
	storageTestMu.Unlock()
	defer func() {
		storageTestMu.Lock()
		delete(activeStorageTests, testKey)
		storageTestMu.Unlock()
	}()

	if err := testStorageProviderConnection(provider); err != nil {
		return StorageConnectionTestResult{OK: false, Message: err.Error()}, nil
	}
	checkedAt := now()
	digest := storageProviderTestDigest(provider)
	provider.TestedAt = checkedAt
	provider.TestedDigest = digest
	if _, err := upsertPlatformStorageLocation(provider); err != nil {
		return StorageConnectionTestResult{}, err
	}
	return StorageConnectionTestResult{OK: true, Message: "连接测试通过", TestedAt: checkedAt, TestedDigest: digest}, nil
}

func adminStorageProviderDraft(index int, providerInput *model.StorageProvider) (model.StorageProvider, error) {
	settings, err := currentNormalizedSettings()
	if err != nil {
		return model.StorageProvider{}, err
	}
	storageSetting := settings.Private.Storage
	if index < 0 || index >= len(storageSetting.Providers) {
		if providerInput == nil {
			return model.StorageProvider{}, safeMessageError{message: "对象存储配置不存在"}
		}
		return normalizeStorageProvider(*providerInput), nil
	}
	provider := storageSetting.Providers[index]
	if providerInput != nil {
		saved := storageSetting.Providers[index]
		provider = normalizeStorageProvider(*providerInput)
		if strings.TrimSpace(provider.SecretAccessKey) == "" {
			provider.SecretAccessKey = saved.SecretAccessKey
		}
		if strings.TrimSpace(provider.SessionToken) == "" {
			provider.SessionToken = saved.SessionToken
		}
	}
	return provider, nil
}

func testStorageProviderConnection(provider model.StorageProvider) error {
	provider = normalizeStorageProvider(provider)
	if provider.Type != model.StorageProviderTypeS3 {
		return safeMessageError{message: "仅支持对象存储连接测试"}
	}
	prefix := strings.Trim(strings.TrimSpace(provider.PathPrefix), "/")
	objectKey := path.Join(prefix, ".mfncanvas-tests", uuid.NewString())
	payload := []byte("mfncanvas-storage-connection-test")
	setting, err := storageSettingsForProvider(provider, true)
	if err != nil {
		return err
	}
	serviceName := setting.ServiceName()
	if _, err := storage.PutObject(setting, objectKey, "text/plain", int64(len(payload)), bytes.NewReader(payload)); err != nil {
		return safeMessageError{message: "写入测试失败：" + storage.DescribeStorageError(err, serviceName)}
	}
	defer func() { _ = storage.DeleteObject(setting, objectKey) }()

	stream, err := storage.GetObjectRange(setting, objectKey, "bytes=0-3")
	if err != nil {
		return safeMessageError{message: "读取测试失败：" + storage.DescribeStorageError(err, serviceName)}
	}
	defer stream.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(stream.Body, int64(len(payload))+1024))
	if readErr != nil {
		return safeMessageError{message: "读取测试失败：" + storage.DescribeStorageError(readErr, serviceName)}
	}
	if stream.StatusCode == http.StatusPartialContent {
		if !bytes.Equal(body, payload[:min(len(payload), 4)]) {
			return safeMessageError{message: "Range 读取返回内容与写入不一致（HTTP 206），请检查 Endpoint、Region 与 Bucket 配置"}
		}
		return nil
	}
	if !bytes.Equal(body, payload) {
		return safeMessageError{message: "读取内容与写入不一致（服务端未按 Range 返回 206），请检查 Endpoint、Region 与 Bucket 配置"}
	}
	return nil
}
