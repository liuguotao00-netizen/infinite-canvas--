package service

import (
	"encoding/json"
	"errors"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"
	"unicode/utf8"
)

func safeTaskDiagnosticMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" || !utf8.ValidString(message) || strings.ContainsAny(message, "\r\n\x00") {
		return "任务未完成，请在任务中心查看诊断"
	}
	lower := strings.ToLower(message)
	for _, marker := range []string{"http://", "https://", "file://", "authorization", "cookie", "secret", "token", "api_key", "apikey", "x-api-key", "stack trace", "traceback"} {
		if strings.Contains(lower, marker) {
			return "任务未完成，请在任务中心查看诊断"
		}
	}
	return storagesvc.TruncateRunes(message, 240)
}

// SafeTaskErrorMessage 返回可向用户展示的任务错误文案，过滤 URL/密钥/堆栈等敏感内容。
func SafeTaskErrorMessage(message string) string {
	return safeTaskDiagnosticMessage(message)
}

func RecordTaskDiagnostic(task *generationdto.Task, phase, code, outcome, retryClass string, cause error) {
	if task == nil {
		return
	}
	var appErr *kernel.AppError
	if errors.As(cause, &appErr) && appErr.Reason != "" {
		code = string(appErr.Reason)
	}
	diagnostic := &generationdto.TaskExecutionDiagnostic{
		Code: code, Phase: phase, TaskSubmitted: outcome == "accepted" || outcome == "submitted",
		SubmissionOutcome: outcome, RetryClass: retryClass,
		SafeMessage: safeTaskDiagnosticMessage(task.Error), DiagnosticID: task.ID,
	}
	raw, _ := json.Marshal(diagnostic)
	task.ExecutionDiagnosticJSON, task.Diagnostic = string(raw), diagnostic
}
