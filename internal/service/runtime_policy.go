package service

import (
	"errors"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

const (
	maxRuntimeUploadMB     int64 = 999
	maxRuntimeStorageGB    int64 = 999
	maxRuntimeDataMB       int64 = 999_999
	maxRuntimeCount        int64 = 999_999_999
	maxUserStoredFileBytes       = int64(1) << 50
)

func DefaultRuntimePolicy() model.RuntimePolicySetting {
	return model.RuntimePolicySetting{
		Resource: model.RuntimeResourcePolicy{
			ResourceUploadMB: 50, GeneratedFileMB: 64, DailyUploadMB: 2048, StoredFileGB: 20,
			StructuredDataMB: 256, TaskDataGB: 1, AssetCount: 2_000, CanvasCount: 1_000,
			TaskCount: 20_000, APICallLogCount: 100_000, RecycleBinRetentionDays: 30,
			AgentHistoryMB: 256, AgentHistoryGlobalMB: 8192,
		},
		Storage: model.RuntimeStoragePolicy{
			TransferTimeoutSeconds: 120, AccessURLTTLSeconds: 14_400, ProviderAccessURLTTLSeconds: 14_400,
			NonSeekableBufferMB: 64, ErrorBodyKB: 1,
		},
	}
}

func megabytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return n << 20
}

func gigabytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return n << 30
}

func capStoredFileLimit(value int64) int64 {
	if value < 0 || value > maxUserStoredFileBytes {
		return maxUserStoredFileBytes
	}
	return value
}

func clampRuntimeInt64(value, min, max, fallback int64) int64 {
	if value <= 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func clampRuntimeInt(value, min, max, fallback int) int {
	return int(clampRuntimeInt64(int64(value), int64(min), int64(max), int64(fallback)))
}

func normalizeRuntimePolicy(value model.RuntimePolicySetting) model.RuntimePolicySetting {
	def := DefaultRuntimePolicy()
	res := value.Resource
	res.ResourceUploadMB = clampRuntimeInt64(res.ResourceUploadMB, 1, maxRuntimeUploadMB, def.Resource.ResourceUploadMB)
	res.GeneratedFileMB = clampRuntimeInt64(res.GeneratedFileMB, 1, maxRuntimeUploadMB, def.Resource.GeneratedFileMB)
	res.DailyUploadMB = clampRuntimeInt64(res.DailyUploadMB, 1, maxRuntimeDataMB, def.Resource.DailyUploadMB)
	res.StoredFileGB = clampRuntimeInt64(res.StoredFileGB, 1, maxRuntimeStorageGB, def.Resource.StoredFileGB)
	res.StructuredDataMB = clampRuntimeInt64(res.StructuredDataMB, 1, maxRuntimeDataMB, def.Resource.StructuredDataMB)
	res.TaskDataGB = clampRuntimeInt64(res.TaskDataGB, 1, maxRuntimeStorageGB, def.Resource.TaskDataGB)
	res.AssetCount = clampRuntimeInt64(res.AssetCount, 1, maxRuntimeCount, def.Resource.AssetCount)
	res.CanvasCount = clampRuntimeInt64(res.CanvasCount, 1, maxRuntimeCount, def.Resource.CanvasCount)
	res.TaskCount = clampRuntimeInt64(res.TaskCount, 1, maxRuntimeCount, def.Resource.TaskCount)
	res.APICallLogCount = clampRuntimeInt64(res.APICallLogCount, 1, maxRuntimeCount, def.Resource.APICallLogCount)
	if res.RecycleBinRetentionDays < 0 || res.RecycleBinRetentionDays > 365 {
		res.RecycleBinRetentionDays = def.Resource.RecycleBinRetentionDays
	}
	res.AgentHistoryMB = clampRuntimeInt64(res.AgentHistoryMB, 1, maxRuntimeDataMB, def.Resource.AgentHistoryMB)
	res.AgentHistoryGlobalMB = clampRuntimeInt64(res.AgentHistoryGlobalMB, 1, 16_777_216, def.Resource.AgentHistoryGlobalMB)
	st := value.Storage
	st.TransferTimeoutSeconds = clampRuntimeInt(st.TransferTimeoutSeconds, 10, 3600, def.Storage.TransferTimeoutSeconds)
	st.AccessURLTTLSeconds = clampRuntimeInt(st.AccessURLTTLSeconds, 60, 2_592_000, def.Storage.AccessURLTTLSeconds)
	st.ProviderAccessURLTTLSeconds = clampRuntimeInt(st.ProviderAccessURLTTLSeconds, 300, 86_400, def.Storage.ProviderAccessURLTTLSeconds)
	st.NonSeekableBufferMB = clampRuntimeInt64(st.NonSeekableBufferMB, 1, maxRuntimeUploadMB, def.Storage.NonSeekableBufferMB)
	st.ErrorBodyKB = clampRuntimeInt64(st.ErrorBodyKB, 1, 1024, def.Storage.ErrorBodyKB)
	return model.RuntimePolicySetting{Resource: res, Storage: st}
}

func RuntimePolicy() (model.RuntimePolicySetting, error) {
	return RuntimePolicyTx(nil)
}

func RuntimePolicyTx(tx *gorm.DB) (model.RuntimePolicySetting, error) {
	settings, err := repository.GetSettingsTx(tx)
	if err != nil {
		return model.RuntimePolicySetting{}, err
	}
	return normalizeRuntimePolicy(settings.Private.Runtime), nil
}

func SaveAdminRuntimePolicy(input model.RuntimePolicySetting) (model.RuntimePolicySetting, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.RuntimePolicySetting{}, err
	}
	settings.Private.Runtime = normalizeRuntimePolicy(input)
	if _, err := saveSettings(settings, now()); err != nil {
		return model.RuntimePolicySetting{}, err
	}
	return settings.Private.Runtime, nil
}

func ResetAdminRuntimePolicy() (model.RuntimePolicySetting, error) {
	return SaveAdminRuntimePolicy(DefaultRuntimePolicy())
}

func policyFileQuotaBytes(policy model.RuntimeResourcePolicy) int64 {
	return capStoredFileLimit(gigabytes(policy.StoredFileGB))
}

func requireRuntimePolicy() model.RuntimePolicySetting {
	policy, err := RuntimePolicy()
	if err != nil {
		return DefaultRuntimePolicy()
	}
	return policy
}

var errRuntimePolicyMissing = errors.New("runtime policy missing")
