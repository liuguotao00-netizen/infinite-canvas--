package application

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	logsservice "mfncanvas/internal/modules/logs/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// LogUpstreamCall 出站层统一埋点入口：用 ctx 元信息补全归属字段并走 LogAPICall。
func (svc Service) LogUpstreamCall(ctx context.Context, call logsdto.ApiCallLog) {
	store := svc.store
	meta := logsservice.ProviderAnalyticsFromContext(ctx)
	if call.UserID == "" {
		call.UserID = meta.UserID
	}
	if call.TaskID == "" {
		call.TaskID = meta.TaskID
	}
	if call.TraceID == "" {
		call.TraceID = meta.TraceID
	}
	if call.RequestID == "" {
		call.RequestID = meta.RequestID
	}
	if call.BillingOrderID == "" {
		call.BillingOrderID = meta.BillingOrderID
	}
	if call.ChannelID == "" {
		call.ChannelID = meta.ChannelID
	}
	if call.Model == "" {
		call.Model = meta.Model
	}
	if call.Capability == "" {
		call.Capability = meta.Capability
	}
	if call.Operation == "" {
		call.Operation = meta.Operation
	}
	if call.ProviderRequestID == "" {
		call.ProviderRequestID = meta.ProviderRequestID
	}
	if call.VideoSeconds <= 0 && meta.VideoSeconds > 0 {
		call.VideoSeconds = meta.VideoSeconds
	}
	if call.RouteRun == 0 {
		call.RouteRun = meta.RouteRun
	}
	if call.Source == "" {
		call.Source = "backend-task"
	}
	if call.GenerationContentJSON == "" {
		call.GenerationContentJSON = meta.GenerationContentJSON
	}
	if call.APICallProtocol.ProtocolPluginID == "" && call.APICallProtocol.ProtocolProviderID == "" && (meta.APICallProtocol.ProtocolPluginID != "" || meta.APICallProtocol.ProtocolProviderID != "") {
		call.APICallProtocol = meta.APICallProtocol
	}
	if strings.TrimSpace(call.RequestKind) == "" {
		if svc.deps.ProviderRequestKindFromContext != nil {
			call.RequestKind = svc.deps.ProviderRequestKindFromContext(ctx)
		}
	}
	_ = svc.LogAPICall(store, ctx, call)
}

// LogAPICall 唯一写入口：补全、生成快照、补全用量、poll 合并、配额校验后落库。
// 日志只保存只读快照，不回写账单或任务的供应商请求号。
func (svc Service) LogAPICall(store *gorm.DB, ctx context.Context, call logsdto.ApiCallLog) error {
	meta := logsservice.ProviderAnalyticsFromContext(ctx)
	if call.ProviderRequestID == "" {
		call.ProviderRequestID = meta.ProviderRequestID
	}
	if call.VideoSeconds <= 0 && meta.VideoSeconds > 0 {
		call.VideoSeconds = meta.VideoSeconds
	}
	if call.RouteRun == 0 {
		call.RouteRun = meta.RouteRun
	}
	if call.APICallProtocol.ProtocolPluginID == "" && call.APICallProtocol.ProtocolProviderID == "" && (meta.APICallProtocol.ProtocolPluginID != "" || meta.APICallProtocol.ProtocolProviderID != "") {
		call.APICallProtocol = meta.APICallProtocol
	}
	// 当仅携带提供方或插件 ID 时，在唯一落库入口同时支持按 ProtocolProviderID 与 ProtocolPluginID 双向查 pluginruntime，
	// 补全官方插件包名称、ID 与版本，保证管理端展示完整。
	if (call.APICallProtocol.ProtocolProviderID != "" || call.APICallProtocol.ProtocolPluginID != "") &&
		(call.APICallProtocol.ProtocolPluginName == "" || call.APICallProtocol.ProtocolPluginID == "" || call.APICallProtocol.ProtocolPluginVersion == "") {
		if call.APICallProtocol.ProtocolProviderID != "" {
			resolved := svc.protocolAnalyticsMeta(call.APICallProtocol.ProtocolProviderID, "", "")
			call.APICallProtocol.ProtocolPluginID = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolPluginID, resolved.ProtocolPluginID)
			call.APICallProtocol.ProtocolPluginName = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolPluginName, resolved.ProtocolPluginName)
			call.APICallProtocol.ProtocolPluginVersion = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolPluginVersion, resolved.ProtocolPluginVersion)
			call.APICallProtocol.ProtocolProviderID = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolProviderID, resolved.ProtocolProviderID)
		}
		if call.APICallProtocol.ProtocolPluginID != "" &&
			(call.APICallProtocol.ProtocolPluginName == "" || call.APICallProtocol.ProtocolPluginVersion == "") {
			bindingPayload, _ := json.Marshal(struct {
				PluginID   string `json:"pluginId,omitempty"`
				ProviderID string `json:"providerId,omitempty"`
			}{
				PluginID:   strings.TrimSpace(call.APICallProtocol.ProtocolPluginID),
				ProviderID: strings.TrimSpace(call.APICallProtocol.ProtocolProviderID),
			})
			resolved := svc.protocolAnalyticsMeta(call.APICallProtocol.ProtocolPluginID, "", string(bindingPayload))
			call.APICallProtocol.ProtocolPluginID = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolPluginID, resolved.ProtocolPluginID)
			call.APICallProtocol.ProtocolPluginName = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolPluginName, resolved.ProtocolPluginName)
			call.APICallProtocol.ProtocolPluginVersion = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolPluginVersion, resolved.ProtocolPluginVersion)
			call.APICallProtocol.ProtocolProviderID = kernel.FirstNonBlankRaw(call.APICallProtocol.ProtocolProviderID, resolved.ProtocolProviderID)
		}
	}
	if strings.TrimSpace(call.ID) == "" {
		call.ID = uuid.NewString()
	}
	if call.CreatedAt.IsZero() {
		call.CreatedAt = time.Now()
	}
	if call.StartedAt.IsZero() {
		call.StartedAt = call.CreatedAt.Add(-time.Duration(call.DurationMs) * time.Millisecond)
	}
	if strings.TrimSpace(call.RequestKind) == "" && svc.deps.ProviderRequestKindFromContext != nil {
		call.RequestKind = svc.deps.ProviderRequestKindFromContext(ctx)
	}
	if strings.TrimSpace(call.RequestKind) == "" {
		call.RequestKind = logsservice.ApiCallRequestKindFromMethod(call.Method)
	}
	if strings.TrimSpace(call.Capability) == "" && strings.Contains(call.Path, "/videos") {
		call.Capability = "video"
	}
	call.UpstreamURL = logsservice.RedactLogURL(call.UpstreamURL)
	// 生成快照必须从截断前的请求体构建，否则大请求体会丢失提示词或参考素材。
	originalRequestBody := call.RequestBody
	requestBodyTruncated := len(originalRequestBody) > logsservice.ApiLogRequestTextLimit
	svc.captureAPILogGenerationFromBody(&call, originalRequestBody, requestBodyTruncated)
	call.RequestBody = logsservice.TruncateLogText(logsservice.RedactLogText(call.RequestBody), logsservice.ApiLogRequestTextLimit)
	call.ResponseBody = logsservice.TruncateLogText(logsservice.RedactLogText(call.ResponseBody), logsservice.ApiLogRequestTextLimit)
	if failed := logsservice.IsAPICallFailed(call); failed {
		call.Status = logsdto.ApiCallStatusFailed
	} else if call.Status == "" {
		call.Status = logsdto.ApiCallStatusSucceeded
	}
	if strings.TrimSpace(call.Error) != "" || call.Status == logsdto.ApiCallStatusFailed {
		failedFlag := call.Status == logsdto.ApiCallStatusFailed || call.StatusCode >= 400
		call.Error = logsservice.TruncateLogText(logsservice.RedactLogText(logsservice.NormalizeAPICallErrorLog(call.Error, call.ResponseBody, &failedFlag)), logsservice.ApiLogErrorTextLimit)
	}
	if strings.TrimSpace(call.ErrorCode) == "" {
		call.ErrorCode = extractAPICallErrorCode(call)
	}
	call.RequestBody = logsservice.FormatStoredAPICallBody(call.RequestBody)
	call.ResponseBody = logsservice.NormalizeAPICallResponseLog(call.ResponseBody, call.Error, call.Status == logsdto.ApiCallStatusFailed || call.StatusCode >= 400 || logsservice.ResponseIndicatesFailure(call.ResponseBody))
	_, err := logsservice.EnrichAPICallLog(&call, []byte(call.ResponseBody))
	estimateAPICallCost(store, &call, svc.deps.PriceTiers)
	if err != nil {
		slog.Warn(fmt.Sprintf("enrich api call log failed err=%v", err))
	}
	if merged, err := svc.mergeAsyncMediaAPICallLog(store, call); err != nil {
		return err
	} else if merged {
		return nil
	}
	if allow, err := svc.allowAPICallLogWithinQuota(store, call); err != nil {
		return err
	} else if !allow {
		return nil
	}
	if err := logsrepository.NewStore(store).SaveAPICallLog(call); err != nil {
		slog.Warn(fmt.Sprintf("write api call log failed err=%v", err))
		return err
	}
	return nil
}

func extractAPICallErrorCode(call logsdto.ApiCallLog) string {
	if call.Status != logsdto.ApiCallStatusFailed {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal([]byte(call.ResponseBody), &payload) == nil {
		if errObj, ok := payload["error"].(map[string]any); ok {
			if code := kernel.FirstNonBlankRaw(logsservice.StringField(errObj, "code"), logsservice.StringField(errObj, "type")); code != "" {
				return kernel.TruncateRunes(code, 80)
			}
		}
		if code := kernel.FirstNonBlankRaw(logsservice.StringField(payload, "code"), logsservice.StringField(payload, "error_code")); code != "" {
			return kernel.TruncateRunes(code, 80)
		}
	}
	if call.StatusCode >= 400 {
		switch call.StatusCode {
		case 401, 403:
			return "http_unauthorized"
		case 429:
			return "http_rate_limited"
		}
		return fmt.Sprintf("http_%d", call.StatusCode)
	}
	message := strings.ToLower(call.Error)
	if strings.Contains(message, "timeout") || strings.Contains(message, "超时") {
		return "timeout"
	}
	return "provider_error"
}

// mergeAsyncMediaAPICallLog 把异步媒体的 poll 并入同任务 create 根日志。
func (svc Service) mergeAsyncMediaAPICallLog(store *gorm.DB, call logsdto.ApiCallLog) (bool, error) {
	if call.RequestKind != logsdto.ApiCallRequestKindPoll {
		return false, nil
	}
	if call.Capability != "image" && call.Capability != "video" && call.Capability != "audio" {
		return false, nil
	}
	if strings.TrimSpace(call.TaskID) == "" && strings.TrimSpace(call.ProviderRequestID) == "" {
		return false, nil
	}
	root, err := logsrepository.NewStore(store).AsyncMediaAPICallRoot(call)
	if err != nil || root == nil {
		return false, nil
	}
	err = logsrepository.NewStore(store).UpdateAsyncMediaAPICallRoot(root.ID, func(current *logsdto.ApiCallLog) map[string]any {
		updates := map[string]any{"poll_count": current.PollCount + 1}
		if strings.TrimSpace(call.ProviderStatus) != "" {
			updates["provider_status"] = call.ProviderStatus
		}
		if strings.TrimSpace(call.ProviderRequestID) != "" {
			updates["provider_request_id"] = call.ProviderRequestID
		}
		startedAt := current.StartedAt
		if startedAt.IsZero() {
			startedAt = current.CreatedAt
			updates["started_at"] = startedAt
		}
		if elapsed := call.CreatedAt.Sub(startedAt).Milliseconds(); elapsed > current.DurationMs {
			updates["duration_ms"] = elapsed
		}
		if call.StatusCode > 0 && call.Status != logsdto.ApiCallStatusFailed {
			updates["status_code"] = call.StatusCode
		}
		if call.MediaCount > 0 {
			updates["media_count"] = call.MediaCount
		}
		if call.UsageAvailable {
			updates["usage_available"] = true
			updates["input_tokens"] = call.InputTokens
			updates["output_tokens"] = call.OutputTokens
			updates["cached_tokens"] = call.CachedTokens
			updates["cache_write_tokens"] = call.CacheWriteTokens
		}
		providerStatus := strings.ToLower(strings.TrimSpace(call.ProviderStatus))
		switch {
		case logsservice.IsTerminalSuccessStatus(providerStatus):
			updates["status"] = logsdto.ApiCallStatusSucceeded
			updates["error_code"] = ""
			updates["error"] = ""
		case logsservice.IsTerminalFailureStatus(providerStatus):
			updates["status"] = logsdto.ApiCallStatusFailed
			updates["error_code"] = kernel.FirstNonBlankRaw(call.ErrorCode, current.ErrorCode, providerStatus)
			updates["error"] = kernel.FirstNonBlankRaw(call.Error, current.Error, call.ProviderStatus)
		case providerStatus != "":
		default:
		}
		return updates
	})
	if err != nil {
		return true, err
	}
	return true, nil
}

func (svc Service) allowAPICallLogWithinQuota(store *gorm.DB, call logsdto.ApiCallLog) (bool, error) {
	if call.UserID == "" {
		return true, nil
	}
	policy, err := svc.requireRuntimePolicy(store)
	if err != nil {
		return false, err
	}
	if policy.APICallLogCount <= 0 {
		return true, nil
	}
	count, err := logsrepository.NewStore(store).CountVisibleAPICallLogsByUser(call.UserID)
	if err != nil {
		return false, err
	}
	if count < policy.APICallLogCount {
		return true, nil
	}
	if call.Status == logsdto.ApiCallStatusFailed {
		slog.Warn(fmt.Sprintf("api call log quota exceeded but keeping failure evidence: user_id=%s task_id=%s quota=%d", call.UserID, call.TaskID, policy.APICallLogCount))
		return true, nil
	}
	slog.Warn(fmt.Sprintf("api call log dropped by quota: user_id=%s task_id=%s path=%s quota=%d", call.UserID, call.TaskID, call.Path, policy.APICallLogCount))
	if svc.deps.Metrics != nil && svc.deps.Metrics.APILogDrops != nil {
		svc.deps.Metrics.APILogDrops.WithLabelValues("quota").Inc()
	}
	return false, nil
}
