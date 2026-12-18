package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"mfncanvas/internal/service/analytics"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// LogUpstreamCall 出站层统一埋点入口：用 ctx 元信息补全归属字段并走 LogAPICall。
func LogUpstreamCall(ctx context.Context, call model.ApiCallLog) {
	meta := providerAnalyticsFromContext(ctx)
	if call.UserID == "" {
		call.UserID = meta.UserID
	}
	if call.UserDisplayName == "" {
		call.UserDisplayName = meta.UserDisplayName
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
	if call.ChannelName == "" {
		call.ChannelName = meta.ChannelName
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
		call.RequestKind = providerRequestKindFromContext(ctx)
	}
	LogAPICall(ctx, call)
}

// LogAPICall 唯一写入口（对齐 yingce admin_api_call_log.go）：补全、生成快照、补全用量、账单回写、poll 合并、配额校验后落库。
func LogAPICall(ctx context.Context, call model.ApiCallLog) error {
	meta := providerAnalyticsFromContext(ctx)
	if call.ProviderRequestID == "" {
		call.ProviderRequestID = meta.ProviderRequestID
	}
	if call.VideoSeconds <= 0 && meta.VideoSeconds > 0 {
		call.VideoSeconds = meta.VideoSeconds
	}
	if call.RouteRun == 0 {
		call.RouteRun = meta.RouteRun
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
	if strings.TrimSpace(call.RequestKind) == "" {
		call.RequestKind = providerRequestKindFromContext(ctx)
	}
	if strings.TrimSpace(call.RequestKind) == "" {
		call.RequestKind = apiCallRequestKindFromMethod(call.Method)
	}
	if strings.TrimSpace(call.Capability) == "" && strings.Contains(call.Path, "/videos") {
		call.Capability = "video"
	}
	if !call.Billable && (call.Source == "" || call.Source == "backend-task") {
		call.Billable = analytics.ProviderRequestIsBillable(call.Method, call.RequestKind)
	}
	call.UpstreamURL = redactLogURL(call.UpstreamURL)
	call.RequestBody = truncateLogText(redactLogText(call.RequestBody), apiLogRequestTextLimit)
	call.ResponseBody = truncateLogText(redactLogText(call.ResponseBody), apiLogRequestTextLimit)
	if failed := isAPICallFailed(call); failed {
		call.Status = model.ApiCallStatusFailed
	} else if call.Status == "" {
		call.Status = model.ApiCallStatusSucceeded
	}
	if strings.TrimSpace(call.Error) != "" || call.Status == model.ApiCallStatusFailed {
		failedFlag := call.Status == model.ApiCallStatusFailed || call.StatusCode >= 400
		call.Error = truncateLogText(redactLogText(normalizeAPICallErrorLog(call.Error, call.ResponseBody, &failedFlag)), apiLogErrorTextLimit)
	}
	if strings.TrimSpace(call.ErrorCode) == "" {
		call.ErrorCode = extractAPICallErrorCode(call)
	}
	call.RequestBody = formatStoredAPICallBody(call.RequestBody)
	call.ResponseBody = normalizeAPICallResponseLog(call.ResponseBody, call.Error, call.Status == model.ApiCallStatusFailed || call.StatusCode >= 400 || responseIndicatesFailure(call.ResponseBody))
	captureAPILogGeneration(&call)
	_, err := analytics.EnrichAPICallLog(&call, []byte(call.ResponseBody))
	if err != nil {
		log.Printf("enrich api call log failed err=%v", err)
	}
	if call.RequestKind == model.ApiCallRequestKindCreate && call.Status == model.ApiCallStatusSucceeded && call.BillingOrderID != "" && call.ProviderRequestID != "" {
		if err := repository.UpdateBillingOrderProviderRequestID(call.BillingOrderID, call.ProviderRequestID); err != nil {
			log.Printf("provider billing request id update failed: billing_order_id=%s error=%v", call.BillingOrderID, err)
		}
	}
	if merged, err := mergeAsyncMediaAPICallLog(call); err != nil {
		return err
	} else if merged {
		return nil
	}
	if allow, err := allowAPICallLogWithinQuota(call); err != nil {
		return err
	} else if !allow {
		return nil
	}
	if err := repository.SaveAPICallLog(call); err != nil {
		log.Printf("write api call log failed err=%v", err)
		return err
	}
	return nil
}

func isAPICallFailed(call model.ApiCallLog) bool {
	if call.Status == model.ApiCallStatusFailed {
		return true
	}
	if strings.TrimSpace(call.Error) != "" {
		return true
	}
	return call.StatusCode >= 400
}

func extractAPICallErrorCode(call model.ApiCallLog) string {
	if call.Status != model.ApiCallStatusFailed {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal([]byte(call.ResponseBody), &payload) == nil {
		if errObj, ok := payload["error"].(map[string]any); ok {
			if code := firstNonEmpty(stringField(errObj, "code"), stringField(errObj, "type")); code != "" {
				return truncateRunes(code, 80)
			}
		}
		if code := firstNonEmpty(stringField(payload, "code"), stringField(payload, "error_code")); code != "" {
			return truncateRunes(code, 80)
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
func mergeAsyncMediaAPICallLog(call model.ApiCallLog) (bool, error) {
	if call.RequestKind != model.ApiCallRequestKindPoll {
		return false, nil
	}
	if call.Capability != "image" && call.Capability != "video" && call.Capability != "audio" {
		return false, nil
	}
	if strings.TrimSpace(call.TaskID) == "" && strings.TrimSpace(call.ProviderRequestID) == "" {
		return false, nil
	}
	root, err := repository.AsyncMediaAPICallRoot(call)
	if err != nil || root == nil {
		return false, nil
	}
	err = repository.UpdateAsyncMediaAPICallRoot(root.ID, func(current *model.ApiCallLog) map[string]any {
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
		if call.StatusCode > 0 && call.Status != model.ApiCallStatusFailed {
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
		case isTerminalSuccessStatus(providerStatus):
			updates["status"] = model.ApiCallStatusSucceeded
			updates["error_code"] = ""
			updates["error"] = ""
		case isTerminalFailureStatus(providerStatus):
			updates["status"] = model.ApiCallStatusFailed
			updates["error_code"] = firstNonEmpty(call.ErrorCode, current.ErrorCode, providerStatus)
			updates["error"] = firstNonEmpty(call.Error, current.Error, call.ProviderStatus)
		case providerStatus != "":
			// 处理中状态只记录上游进度，不提前把创建日志标成成功/失败。
		default:
			// 无上游状态时，poll 的网络/HTTP 失败属于瞬时轮询错误，不覆盖创建根日志状态。
		}
		return updates
	})
	if err != nil {
		return true, err
	}
	if providerRequestID := strings.TrimSpace(call.ProviderRequestID); providerRequestID != "" {
		if orderID := firstNonEmpty(call.BillingOrderID, root.BillingOrderID); orderID != "" {
			if updateErr := repository.UpdateBillingOrderProviderRequestID(orderID, providerRequestID); updateErr != nil {
				log.Printf("provider billing request id update failed: billing_order_id=%s error=%v", orderID, updateErr)
			}
		}
	}
	return true, nil
}

func isTerminalSuccessStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "success", "completed", "complete", "done", "finished", "ready", "ok":
		return true
	default:
		return false
	}
}

func isTerminalFailureStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "failure", "error", "cancelled", "canceled", "expired", "timeout", "rejected", "incomplete":
		return true
	default:
		return false
	}
}

func allowAPICallLogWithinQuota(call model.ApiCallLog) (bool, error) {
	if call.UserID == "" {
		return true, nil
	}
	policy := requireRuntimePolicy()
	if policy.Resource.APICallLogCount <= 0 {
		return true, nil
	}
	count, err := repository.CountVisibleAPICallLogsByUser(call.UserID)
	if err != nil {
		return true, nil
	}
	if count < policy.Resource.APICallLogCount {
		return true, nil
	}
	if call.Status == model.ApiCallStatusFailed {
		log.Printf("api call log quota exceeded but keeping failure evidence: user_id=%s task_id=%s quota=%d", call.UserID, call.TaskID, policy.Resource.APICallLogCount)
		return true, nil
	}
	log.Printf("api call log dropped by quota: user_id=%s task_id=%s path=%s quota=%d", call.UserID, call.TaskID, call.Path, policy.Resource.APICallLogCount)
	return false, nil
}
