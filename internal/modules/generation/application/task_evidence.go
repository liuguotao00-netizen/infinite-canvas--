package application

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/shared/billingrules"
)

// baseSettlementEvidence 从任务输入/执行信封构造计费证据基础字段（不含终态判定与音频/Token 实测证据）。
// 必须透传调用方事务 tx（或外层 store），禁止在事务内逃逸访问外层连接池。
func (svc Service) baseSettlementEvidence(store *gorm.DB, task *generationdto.Task) billingdto.SettlementEvidence {
	evidence := billingdto.SettlementEvidence{RecordedAt: time.Now().UTC().Format(time.RFC3339)}
	if task == nil {
		return evidence
	}
	if store == nil {
		store = svc.store
	}
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	input := exec.InputMap
	if input == nil {
		input = map[string]any{}
	}
	channelID := strings.TrimSpace(exec.ChannelID)
	if channelID == "" {
		if config, ok := input["config"].(map[string]any); ok {
			channelID = strings.TrimSpace(generationsvc.TaskConfigString(config, "channelId"))
		}
	}
	evidence.TaskType = task.Type
	evidence.ModelKey = kernelFirstNonBlank(task.Model, exec.ModelKey)
	evidence.ChannelID = channelID
	evidence.Capability = taskCapability(task.Type, exec.Capability)
	evidence.ProviderRequestID = strings.TrimSpace(task.ProviderRequestID)
	evidence.VideoSeconds = taskVideoSeconds(task.Type, input, exec)
	if store != nil && strings.TrimSpace(task.UserID) != "" {
		// 构造终态计费证据时复核站内参考视频权威时长，绝不盲信任务 JSON 中历史客户端传值。
		_ = resolveAuthoritativeReferenceVideos(store, task.UserID, input, false)
	}
	billInput := generationsvc.GenerationInputForBilling(input)
	if usage := referenceVideoUsageFromTaskInput(input, billInput); usage.Count > 0 {
		evidence.ReferenceVideoSeconds = usage.Seconds
	}
	return evidence
}

// buildRestoreRefundedChargeRequest 严格按已退款账单的 BillingMode 构造补扣证据，
// 避免对 fixed_request / token / image_usage 无条件塞入 DurationMs 导致 400 拒绝。
func buildRestoreRefundedChargeRequest(order *generationdto.BillingOrderView, task *generationdto.Task, evidence billingdto.SettlementEvidence, note string) billingsvc.AdminSettlementEvidenceRequest {
	providerReqID := ""
	if task != nil {
		providerReqID = strings.TrimSpace(task.ProviderRequestID)
	}
	if providerReqID == "" {
		providerReqID = strings.TrimSpace(evidence.ProviderRequestID)
	}
	req := billingsvc.AdminSettlementEvidenceRequest{
		ProviderRequestID: providerReqID,
		Note:              note,
		Action:            "charge",
	}
	if order == nil {
		return req
	}
	switch strings.ToLower(strings.TrimSpace(order.BillingMode)) {
	case billingdto.BillingModePerSecond:
		if evidence.AudioDurationMs > 0 {
			req.DurationMs = evidence.AudioDurationMs
		} else if evidence.VideoSeconds > 0 {
			req.DurationMs = evidence.VideoSeconds * 1000
		} else if order.BusinessQuantity > 0 {
			req.DurationMs = order.BusinessQuantity * 1000
		} else if order.ReservedAmountMicrocredits > 0 {
			req.AmountMicrocredits = order.ReservedAmountMicrocredits
		}
	case billingdto.BillingModeToken:
		if evidence.TokenUsage != nil && evidence.TokenUsage.Available &&
			(evidence.TokenUsage.InputTokens > 0 || evidence.TokenUsage.OutputTokens > 0 || evidence.TokenUsage.CachedTokens > 0 || evidence.TokenUsage.CacheWriteTokens > 0) {
			req.InputTokens = evidence.TokenUsage.InputTokens
			req.OutputTokens = evidence.TokenUsage.OutputTokens
			req.CachedTokens = evidence.TokenUsage.CachedTokens
			req.CacheWriteTokens = evidence.TokenUsage.CacheWriteTokens
		} else if order.UsageAvailable && (order.InputTokens > 0 || order.OutputTokens > 0 || order.CachedTokens > 0 || order.CacheWriteTokens > 0) {
			req.InputTokens = order.InputTokens
			req.OutputTokens = order.OutputTokens
			req.CachedTokens = order.CachedTokens
			req.CacheWriteTokens = order.CacheWriteTokens
		} else if order.ActualAmountMicrocredits > 0 {
			req.AmountMicrocredits = order.ActualAmountMicrocredits
		} else if order.ReservedAmountMicrocredits > 0 {
			req.AmountMicrocredits = order.ReservedAmountMicrocredits
		}
	case billingdto.BillingModeImageUsage:
		// 订单已保存 ImageUsageJSON 时保持零参，由计费服务按图片实际用量快照精准核定；否则回退预授权金额。
		if strings.TrimSpace(order.ImageUsageJSON) == "" && order.ReservedAmountMicrocredits > 0 {
			req.AmountMicrocredits = order.ReservedAmountMicrocredits
		}
	default:
		// fixed_request 及兜底模式直接按预授权金额补扣，绝不附加 DurationMs。
		if order.ReservedAmountMicrocredits > 0 {
			req.AmountMicrocredits = order.ReservedAmountMicrocredits
		}
	}
	return req
}

func kernelFirstNonBlank(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func taskCapability(taskType, execCapability string) string {
	if strings.TrimSpace(execCapability) != "" {
		return strings.TrimSpace(execCapability)
	}
	switch strings.TrimSpace(taskType) {
	case "canvas_text":
		return "text"
	case "canvas_image":
		return "image"
	case "canvas_audio":
		return "audio"
	case "canvas_video", "video":
		return "video"
	default:
		return ""
	}
}

func taskVideoSeconds(taskType string, input map[string]any, exec generationsvc.TaskExecEnvelope) int64 {
	if seconds := int64(generationsvc.CanonicalVideoSeconds(taskType, input)); seconds > 0 {
		return seconds
	}
	if seconds := parsePositiveSeconds(exec.VideoSeconds); seconds > 0 {
		return seconds
	}
	billInput := generationsvc.GenerationInputForBilling(input)
	return parsePositiveSeconds(generationsvc.TaskConfigString(map[string]any(billInput), "videoSeconds"))
}

func parsePositiveSeconds(raw string) int64 {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
		return seconds
	}
	if seconds, err := strconv.ParseFloat(value, 64); err == nil && seconds > 0 {
		return int64(seconds)
	}
	return 0
}

// audioEvidenceFromResult 在结果被改写为存储引用前从原始结果测量音频时长：
// 优先 ffmpeg 实测内联音频字节；解码失败时回退结果里的 duration 元数据；都没有则标记 unavailable。
func audioEvidenceFromResult(result map[string]any) (int64, string, string) {
	if len(result) == 0 {
		return 0, billingdto.AudioEvidenceUnavailable, "音频结果为空，缺少时长证据"
	}
	var ms int64
	var data []byte
	billingsvc.CollectAudioEvidence(result, 0, &ms, &data)
	if rawMedia, ok := result["media"].([]any); ok {
		for _, entry := range rawMedia {
			item, _ := entry.(map[string]any)
			if item == nil {
				continue
			}
			mediaType := strings.ToLower(strings.TrimSpace(generationsvc.TaskResultString(item, "mediaType")))
			if mediaType != "" && mediaType != "audio" {
				continue
			}
			billingsvc.CollectAudioEvidence(item, 0, &ms, &data)
		}
	}
	if len(data) > 0 {
		measured, err := billingsvc.MeasureAudioBytes(data)
		if err == nil && measured > 0 {
			return measured, billingdto.AudioEvidenceFFmpeg, ""
		}
		if ms > 0 {
			return ms, billingdto.AudioEvidenceMetadata, ""
		}
		message := "音频时长测量失败"
		if err != nil {
			message = storagesvc.TruncateRunes(err.Error(), 240)
		}
		return 0, billingdto.AudioEvidenceUnavailable, message
	}
	if ms > 0 {
		return ms, billingdto.AudioEvidenceMetadata, ""
	}
	return 0, billingdto.AudioEvidenceUnavailable, "音频结果缺少有效时长证据"
}

// evidenceFromPersistedResult 用于人工恢复等已经落库结果的场景，从结果 JSON 提取音频证据。
func evidenceFromPersistedResult(task *generationdto.Task) (int64, string, string) {
	if task == nil || strings.TrimSpace(task.ResultJSON) == "" {
		return 0, billingdto.AudioEvidenceUnavailable, "任务结果为空"
	}
	var payload map[string]any
	if json.Unmarshal([]byte(task.ResultJSON), &payload) != nil {
		return 0, billingdto.AudioEvidenceUnavailable, "任务结果格式无效"
	}
	return audioEvidenceFromResult(payload)
}

// tokenUsageEvidence 将上游响应解析为计费证据；解析器缺失/响应缺失/解析失败均记录为不可用，
// 由账单 Finalize 在事务内转为 uncertain，而不回滚已经交付的任务成功终态。
func (svc Service) tokenUsageEvidence(usageBody []byte, capability string) *billingdto.SettlementTokenUsage {
	if len(strings.TrimSpace(string(usageBody))) == 0 {
		return &billingdto.SettlementTokenUsage{Available: false, Error: "缺少上游 Token 用量响应"}
	}
	if svc.deps.Billing.ParseTokenUsage == nil {
		return &billingdto.SettlementTokenUsage{Available: false, Error: "Token 用量解析器未配置"}
	}
	parsed, err := svc.deps.Billing.ParseTokenUsage(usageBody, capability)
	if err != nil || !parsed.Available {
		message := "上游响应缺少 Token 用量"
		if err != nil {
			message = storagesvc.TruncateRunes(err.Error(), 240)
		}
		return &billingdto.SettlementTokenUsage{Available: false, Error: message}
	}
	return &billingdto.SettlementTokenUsage{
		InputTokens: parsed.InputTokens, OutputTokens: parsed.OutputTokens,
		CachedTokens: parsed.CachedTokens, CacheWriteTokens: parsed.CacheWriteTokens,
		Available: true, Source: billingrules.UsageSourceProvider,
	}
}

// finalizeTaskOutcomeInTx 在任务终态事务内调用 billing 唯一终态入口。
func (svc Service) finalizeTaskOutcomeInTx(tx *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
	if strings.TrimSpace(orderID) == "" || svc.deps.Billing.FinalizeTaskOutcomeInTx == nil {
		return nil
	}
	return svc.deps.Billing.FinalizeTaskOutcomeInTx(tx, orderID, outcome)
}

// lockTaskSettlementAccountTx 在任务终态事务写入任务行前预锁账单归属算力账户：
// 统一锁序为 用户行 → 算力账户 → ... → 任务/账单/订单。
func (svc Service) lockTaskSettlementAccountTx(tx *gorm.DB, orderID string) error {
	if strings.TrimSpace(orderID) == "" || svc.deps.Billing.LockTaskSettlementAccountTx == nil {
		return nil
	}
	return svc.deps.Billing.LockTaskSettlementAccountTx(tx, orderID)
}
