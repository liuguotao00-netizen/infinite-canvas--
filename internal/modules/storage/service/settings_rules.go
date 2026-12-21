package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

const (
	storageProviderTypeS3    = storagedto.StorageProviderTypeS3
	storageProviderTypeLocal = storagedto.StorageProviderTypeLocal

	storageVendorLocal      = storagedto.StorageVendorLocal
	storageVendorVolcengine = storagedto.StorageVendorVolcengine
	storageVendorAliyun     = storagedto.StorageVendorAliyun
	storageVendorTencent    = storagedto.StorageVendorTencent
	storageVendorQiniu      = storagedto.StorageVendorQiniu
	storageVendorS3         = storagedto.StorageVendorS3
)

// DefaultRuntimePolicy 与 settings 运行时策略默认值保持一致，避免 storage 依赖 settings/model。
func DefaultRuntimePolicy() storagedto.RuntimePolicy {
	return storagedto.RuntimePolicy{
		Resource: storagedto.RuntimeResourcePolicy{
			ResourceUploadMB: 50, GeneratedFileMB: 64, DailyUploadMB: 2048, StoredFileGB: 20,
			StructuredDataMB: 256, TaskDataGB: 1, AssetCount: 2_000, CanvasCount: 1_000,
			TaskCount: 20_000, APICallLogCount: 100_000, RecycleBinRetentionDays: 30,
			AgentHistoryMB: 256, AgentHistoryGlobalMB: 8192,
		},
		Storage: storagedto.RuntimeStoragePolicy{
			TransferTimeoutSeconds: 120, AccessURLTTLSeconds: 14_400, ProviderAccessURLTTLSeconds: 14_400,
			NonSeekableBufferMB: 64, ErrorBodyKB: 1,
		},
	}
}

// NormalizeRuntimePolicy 依据 settings 同一口径归一化运行时策略快照。
func NormalizeRuntimePolicy(value storagedto.RuntimePolicy) storagedto.RuntimePolicy {
	def := DefaultRuntimePolicy()
	res := value.Resource
	res.ResourceUploadMB = kernel.ClampInt64(res.ResourceUploadMB, 1, 999, def.Resource.ResourceUploadMB)
	res.GeneratedFileMB = kernel.ClampInt64(res.GeneratedFileMB, 1, 999, def.Resource.GeneratedFileMB)
	res.DailyUploadMB = kernel.ClampInt64(res.DailyUploadMB, 1, 999_999, def.Resource.DailyUploadMB)
	res.StoredFileGB = kernel.ClampInt64(res.StoredFileGB, 1, 999, def.Resource.StoredFileGB)
	res.StructuredDataMB = kernel.ClampInt64(res.StructuredDataMB, 1, 999_999, def.Resource.StructuredDataMB)
	res.TaskDataGB = kernel.ClampInt64(res.TaskDataGB, 1, 999, def.Resource.TaskDataGB)
	res.AssetCount = kernel.ClampInt64(res.AssetCount, 1, 999_999_999, def.Resource.AssetCount)
	res.CanvasCount = kernel.ClampInt64(res.CanvasCount, 1, 999_999_999, def.Resource.CanvasCount)
	res.TaskCount = kernel.ClampInt64(res.TaskCount, 1, 999_999_999, def.Resource.TaskCount)
	res.APICallLogCount = kernel.ClampInt64(res.APICallLogCount, 1, 999_999_999, def.Resource.APICallLogCount)
	if res.RecycleBinRetentionDays < 0 || res.RecycleBinRetentionDays > 365 {
		res.RecycleBinRetentionDays = def.Resource.RecycleBinRetentionDays
	}
	res.AgentHistoryMB = kernel.ClampInt64(res.AgentHistoryMB, 1, 999_999, def.Resource.AgentHistoryMB)
	res.AgentHistoryGlobalMB = kernel.ClampInt64(res.AgentHistoryGlobalMB, 1, 16_777_216, def.Resource.AgentHistoryGlobalMB)
	st := value.Storage
	st.TransferTimeoutSeconds = kernel.ClampInt(st.TransferTimeoutSeconds, 10, 3600, def.Storage.TransferTimeoutSeconds)
	st.AccessURLTTLSeconds = kernel.ClampInt(st.AccessURLTTLSeconds, 60, 2_592_000, def.Storage.AccessURLTTLSeconds)
	st.ProviderAccessURLTTLSeconds = kernel.ClampInt(st.ProviderAccessURLTTLSeconds, 300, 86_400, def.Storage.ProviderAccessURLTTLSeconds)
	st.NonSeekableBufferMB = kernel.ClampInt64(st.NonSeekableBufferMB, 1, 999, def.Storage.NonSeekableBufferMB)
	st.ErrorBodyKB = kernel.ClampInt64(st.ErrorBodyKB, 1, 1024, def.Storage.ErrorBodyKB)
	return storagedto.RuntimePolicy{Resource: res, Storage: st}
}

// storageBreakerKey 按 provider 厂商/端点/Bucket 生成熔断 key。
func storageBreakerKey(provider storagedto.StorageProvider) string {
	first := strings.ToLower(strings.TrimSpace(provider.Vendor))
	if first == "" {
		first = strings.ToLower(strings.TrimSpace(provider.Type))
	}
	return strings.Join([]string{first, provider.Endpoint, provider.Bucket}, "\x00")
}
