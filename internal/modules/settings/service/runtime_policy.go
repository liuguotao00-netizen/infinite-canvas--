package service

import (
	"mfncanvas/internal/platform/kernel"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

const (
	maxRuntimeUploadMB     int64 = 999
	maxRuntimeStorageGB    int64 = 999
	maxRuntimeDataMB       int64 = 999_999
	maxRuntimeCount        int64 = 999_999_999
	maxUserStoredFileBytes       = int64(1) << 50
)

func DefaultRuntimePolicy() settingsdto.RuntimePolicySetting {
	return settingsdto.RuntimePolicySetting{
		Resource: settingsdto.RuntimeResourcePolicy{
			ResourceUploadMB: 50, GeneratedFileMB: 64, DailyUploadMB: 2048, StoredFileGB: 20,
			StructuredDataMB: 256, TaskDataGB: 1, AssetCount: 2_000, CanvasCount: 1_000,
			TaskCount: 20_000, APICallLogCount: 100_000, RecycleBinRetentionDays: 30,
			AgentHistoryMB: 256, AgentHistoryGlobalMB: 8192,
			AgentStepMaxOutputTokens: 0, AgentStepTimeoutSeconds: 0,
		},
		Storage: settingsdto.RuntimeStoragePolicy{
			TransferTimeoutSeconds: 120, AccessURLTTLSeconds: 14_400, ProviderAccessURLTTLSeconds: 14_400,
			NonSeekableBufferMB: 64, ErrorBodyKB: 1,
		},
	}
}

func Megabytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return n << 20
}

func CapStoredFileLimit(value int64) int64 {
	if value < 0 || value > maxUserStoredFileBytes {
		return maxUserStoredFileBytes
	}
	return value
}

func NormalizeRuntimePolicy(value settingsdto.RuntimePolicySetting) settingsdto.RuntimePolicySetting {
	def := DefaultRuntimePolicy()
	res := value.Resource
	res.ResourceUploadMB = kernel.ClampInt64(res.ResourceUploadMB, 1, maxRuntimeUploadMB, def.Resource.ResourceUploadMB)
	res.GeneratedFileMB = kernel.ClampInt64(res.GeneratedFileMB, 1, maxRuntimeUploadMB, def.Resource.GeneratedFileMB)
	res.DailyUploadMB = kernel.ClampInt64(res.DailyUploadMB, 1, maxRuntimeDataMB, def.Resource.DailyUploadMB)
	res.StoredFileGB = kernel.ClampInt64(res.StoredFileGB, 1, maxRuntimeStorageGB, def.Resource.StoredFileGB)
	res.StructuredDataMB = kernel.ClampInt64(res.StructuredDataMB, 1, maxRuntimeDataMB, def.Resource.StructuredDataMB)
	res.TaskDataGB = kernel.ClampInt64(res.TaskDataGB, 1, maxRuntimeStorageGB, def.Resource.TaskDataGB)
	res.AssetCount = kernel.ClampInt64(res.AssetCount, 1, maxRuntimeCount, def.Resource.AssetCount)
	res.CanvasCount = kernel.ClampInt64(res.CanvasCount, 1, maxRuntimeCount, def.Resource.CanvasCount)
	res.TaskCount = kernel.ClampInt64(res.TaskCount, 1, maxRuntimeCount, def.Resource.TaskCount)
	res.APICallLogCount = kernel.ClampInt64(res.APICallLogCount, 1, maxRuntimeCount, def.Resource.APICallLogCount)
	if res.RecycleBinRetentionDays < 0 || res.RecycleBinRetentionDays > 365 {
		res.RecycleBinRetentionDays = def.Resource.RecycleBinRetentionDays
	}
	res.AgentHistoryMB = kernel.ClampInt64(res.AgentHistoryMB, 1, maxRuntimeDataMB, def.Resource.AgentHistoryMB)
	res.AgentHistoryGlobalMB = kernel.ClampInt64(res.AgentHistoryGlobalMB, 1, 16_777_216, def.Resource.AgentHistoryGlobalMB)
	if res.AgentStepMaxOutputTokens < 0 || res.AgentStepMaxOutputTokens > 1_000_000 {
		// 只有显式 0 表示不限制；非法/越界值收敛到最大有界值，禁止静默退化为无限制。
		res.AgentStepMaxOutputTokens = 1_000_000
	}
	if res.AgentStepTimeoutSeconds < 0 || res.AgentStepTimeoutSeconds > 3600 {
		// 同上：非法/越界超时收敛到最大有界值，不能变成 0（不限制）。
		res.AgentStepTimeoutSeconds = 3600
	}
	st := value.Storage
	st.TransferTimeoutSeconds = kernel.ClampInt(st.TransferTimeoutSeconds, 10, 3600, def.Storage.TransferTimeoutSeconds)
	st.AccessURLTTLSeconds = kernel.ClampInt(st.AccessURLTTLSeconds, 60, 2_592_000, def.Storage.AccessURLTTLSeconds)
	st.ProviderAccessURLTTLSeconds = kernel.ClampInt(st.ProviderAccessURLTTLSeconds, 300, 86_400, def.Storage.ProviderAccessURLTTLSeconds)
	st.NonSeekableBufferMB = kernel.ClampInt64(st.NonSeekableBufferMB, 1, maxRuntimeUploadMB, def.Storage.NonSeekableBufferMB)
	st.ErrorBodyKB = kernel.ClampInt64(st.ErrorBodyKB, 1, 1024, def.Storage.ErrorBodyKB)
	return settingsdto.RuntimePolicySetting{Resource: res, Storage: st}
}
