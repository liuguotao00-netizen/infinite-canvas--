package service

import (
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
	"strconv"
	"strings"
)

// ValidateAgentTurnCredits 校验受信轮次积分上限并转换为整数微积分（范围/精度/溢出校验）。
func ValidateAgentTurnCredits(maxCredits float64) (int64, error) {
	micro, err := agentbudget.CreditsToMicrocredits(maxCredits)
	if err != nil {
		return 0, kernel.BadRequest(err.Error())
	}
	return micro, nil
}

// ValidateTrustedTaskContext 校验内部建单上下文；拒绝负数/越界上限与非法轮次标识。
func ValidateTrustedTaskContext(trusted *TrustedTaskContext) (string, int64, error) {
	if trusted == nil {
		return "", 0, nil
	}
	turnID := strings.TrimSpace(trusted.AgentTurnID)
	if turnID == "" {
		if trusted.MaxCredits != 0 || trusted.MaxGenerationTasks != 0 || trusted.MaxVideoSeconds != 0 {
			return "", 0, kernel.BadRequest("缺少可信轮次标识")
		}
		return "", 0, nil
	}
	if len(turnID) > 80 {
		return "", 0, kernel.BadRequest("轮次标识过长")
	}
	micro, err := ValidateAgentTurnCredits(trusted.MaxCredits)
	if err != nil {
		return "", 0, err
	}
	if trusted.MaxGenerationTasks < 0 || trusted.MaxVideoSeconds < 0 {
		return "", 0, kernel.BadRequest("轮次额度上限不能为负数")
	}
	return turnID, micro, nil
}

// CanonicalVideoSeconds 从规范化任务输入读取最终视频生成时长（秒）；非视频任务固定为 0。
func CanonicalVideoSeconds(taskType string, input map[string]any) int {
	switch strings.TrimSpace(taskType) {
	case "canvas_video", "video":
	default:
		return 0
	}
	config, _ := input["config"].(map[string]any)
	for _, source := range []map[string]any{config, input} {
		if source == nil {
			continue
		}
		for _, key := range []string{"videoSeconds", "seconds"} {
			if seconds, ok := positiveSeconds(source[key]); ok {
				return seconds
			}
		}
	}
	return 0
}

func positiveSeconds(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, typed > 0
	case int64:
		return int(typed), typed > 0
	case float64:
		if typed > 0 && typed == float64(int(typed)) {
			return int(typed), true
		}
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil && parsed > 0 {
			return parsed, true
		}
	}
	return 0, false
}

// ensureTaskInputConfig 保证 input.config 存在，供选模三分叉读取。
func EnsureTaskInputConfig(input *map[string]any) {
	if input == nil {
		return
	}
	if *input == nil {
		*input = map[string]any{}
	}
	if _, ok := (*input)["config"].(map[string]any); ok {
		return
	}
	(*input)["config"] = map[string]any{}
}

// TaskResultReferencesOnly 等辅助保持任务创建输入准入规则集中在 service 层。

// generationInputForBilling 计费用量只读 config 中的创作参数（与影策准入后写回一致）。
func GenerationInputForBilling(input map[string]any) map[string]any {
	out := map[string]any{}
	config, _ := input["config"].(map[string]any)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "model", "interfaceType", "apiKey", "secretKey", "baseUrl", "headers", "apiFormat", "providerModelKey", "capabilityConfig", "priceTierId", "protocolRelease", "priceRevision", "profileRevision":
			continue
		default:
			out[key] = value
		}
	}
	return out
}

// IsVideoTaskType 判断任务是否属于视频生成任务（视频分析等模型步不在此列）。
func IsVideoTaskType(taskType string) bool {
	switch strings.TrimSpace(taskType) {
	case "canvas_video", "video":
		return true
	default:
		return false
	}
}

// ValidateAudioModeAdmission 强校验音频任务的模式与参考音频约束：
//   - tts 模式严禁携带参考音频；
//   - unified_edit 模式必须携带至少一段参考音频。
func ValidateAudioModeAdmission(audioMode string, referenceAudioCount int) error {
	mode := strings.ToLower(strings.TrimSpace(audioMode))
	switch mode {
	case "":
		return nil
	case "tts":
		if referenceAudioCount > 0 {
			return kernel.BadRequest("TTS 模式（tts）不支持携带参考音频，如需参考音频请使用 unified_edit 模式")
		}
		return nil
	case "unified_edit":
		if referenceAudioCount == 0 {
			return kernel.BadRequest("音频编辑模式（unified_edit）必须携带参考音频")
		}
		return nil
	default:
		return kernel.BadRequest("音频模式无效，仅支持 tts 或 unified_edit")
	}
}
