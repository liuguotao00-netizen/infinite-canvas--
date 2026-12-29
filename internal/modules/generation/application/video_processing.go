package application

import (
	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
)

// resolveAuthoritativeInputReferenceVideos 在选模与能力准入之前，用服务端 resources 权威时长覆写
// 客户端传入的站内 referenceVideos 元数据，避免客户端篡改 source.durationMs 骗过视频处理与报价。
func (svc Service) resolveAuthoritativeInputReferenceVideos(tx *gorm.DB, userID string, input map[string]any, requireAuthoritativeDuration bool) error {
	return resolveAuthoritativeReferenceVideos(tx, userID, input, requireAuthoritativeDuration)
}

// enforceVideoProcessingSourceAuthority 针对视频处理类模型（profile.Video.Processing != nil）
// 强制校验源视频必须来自站内可信资源且具备权威 duration_ms > 0（必要时执行受控探针，否则 400 拒单），
// 并使用服务端权威时长同步重算视频处理准入参数（videoSeconds / fpsBand）。
func (svc Service) enforceVideoProcessingSourceAuthority(tx *gorm.DB, userID string, input map[string]any, profile *channelsvc.ModelCapabilityConfig) error {
	if profile == nil || profile.Video == nil || profile.Video.Processing == nil {
		return nil
	}
	if err := resolveAuthoritativeReferenceVideos(tx, userID, input, true); err != nil {
		return err
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
		input["config"] = config
	}
	return channelsvc.ApplyVideoProcessingAdmission(input, config, profile, channelsvc.VideoProcessingAdmissionExecute)
}
