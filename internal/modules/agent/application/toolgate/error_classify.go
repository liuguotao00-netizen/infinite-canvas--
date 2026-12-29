package toolgate

import (
	"context"
	"errors"
	"net/http"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// ClassifyAppError 将工具或端口层返回的 *kernel.AppError 及标准上下文错误精确映射为工具错误契约，
// 保留 400/403/404/409/429/5xx 的业务语义（invalid_arguments / permission_violation / state_conflict /
// admission_failure / upstream_failure），绝不将明确的业务或上游错误抹成 internal。
func ClassifyAppError(codeFallback string, err error) map[string]any {
	if err == nil {
		return nil
	}
	fallback := strings.TrimSpace(codeFallback)
	if fallback == "" {
		fallback = "tool_execution_failed"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		result := agentservice.ToolErrorResult("timeout", "操作超时，请稍后重试", agentdto.ErrorClassTimeout, agentdto.RequiredActionRetry)
		result["retryable"] = true
		return result
	}
	if errors.Is(err, context.Canceled) {
		return agentservice.ToolErrorResult("cancelled", "操作已取消", agentdto.ErrorClassCancelled, agentdto.RequiredActionReportToUser)
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		code := strings.TrimSpace(string(appErr.Reason))
		if code == "" {
			code = fallback
		}
		message := strings.TrimSpace(appErr.Message)
		if message == "" {
			message = strings.TrimSpace(appErr.Error())
		}
		if message == "" {
			message = "工具执行失败"
		}
		errorClass, requiredAction, retryable := classifyHTTPStatusAndReason(appErr.Status, appErr.Reason, appErr.Retryable)
		result := agentservice.ToolErrorResult(code, message, errorClass, requiredAction)
		result["retryable"] = retryable
		return result
	}
	message := strings.TrimSpace(err.Error())
	if message == "" {
		message = "上游服务执行失败"
	}
	result := agentservice.ToolErrorResult(fallback, message, agentdto.ErrorClassUpstreamFailure, agentdto.RequiredActionReportToUser)
	result["retryable"] = false
	return result
}

func classifyHTTPStatusAndReason(status int, reason kernel.ErrorReason, retryable bool) (errorClass, requiredAction string, outRetryable bool) {
	switch reason {
	case kernel.ReasonAgentBudgetExceeded, kernel.ReasonInsufficientPoolCredits:
		return agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser, false
	}
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments, false
	case http.StatusUnauthorized, http.StatusForbidden:
		return agentdto.ErrorClassPermissionViolation, agentdto.RequiredActionAskUser, false
	case http.StatusNotFound:
		return agentdto.ErrorClassStateConflict, agentdto.RequiredActionRereadCanvas, false
	case http.StatusConflict:
		return agentdto.ErrorClassStateConflict, agentdto.RequiredActionRereadCanvas, true
	case http.StatusPaymentRequired:
		return agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser, false
	case http.StatusTooManyRequests:
		return agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionRetry, true
	case http.StatusGatewayTimeout, http.StatusRequestTimeout:
		return agentdto.ErrorClassTimeout, agentdto.RequiredActionRetry, true
	default:
		if status >= 500 {
			action := agentdto.RequiredActionReportToUser
			if retryable {
				action = agentdto.RequiredActionRetry
			}
			return agentdto.ErrorClassUpstreamFailure, action, retryable
		}
		return agentdto.ErrorClassUpstreamFailure, agentdto.RequiredActionReportToUser, retryable
	}
}
