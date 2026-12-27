package service

import (
	"gorm.io/gorm"

	"mfncanvas/internal/modules/settings/repository"
)

// RuntimeResourcePolicy 是其它模块需要的运行时资源配额窄投影。
type RuntimeResourcePolicy struct {
	AssetCount               int64
	StructuredDataMB         int64
	RecycleBinRetentionDays  int
	APICallLogCount          int64
	AgentStepMaxOutputTokens int64
	AgentStepTimeoutSeconds  int
}

// ReadRuntimeResourcePolicy 读取并归一化运行时资源策略，不暴露 settings/model。
func ReadRuntimeResourcePolicy(tx *gorm.DB) (RuntimeResourcePolicy, error) {
	s, err := repository.GetSettings(tx)
	if err != nil {
		return RuntimeResourcePolicy{}, err
	}
	policy := NormalizeRuntimePolicy(s.Private.Runtime).Resource
	return RuntimeResourcePolicy{
		AssetCount:               policy.AssetCount,
		StructuredDataMB:         policy.StructuredDataMB,
		RecycleBinRetentionDays:  policy.RecycleBinRetentionDays,
		APICallLogCount:          policy.APICallLogCount,
		AgentStepMaxOutputTokens: policy.AgentStepMaxOutputTokens,
		AgentStepTimeoutSeconds:  policy.AgentStepTimeoutSeconds,
	}, nil
}
