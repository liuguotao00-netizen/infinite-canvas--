package service

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	"strings"
)

func IsAPICallFailed(call logsdto.ApiCallLog) bool {
	if call.Status == logsdto.ApiCallStatusFailed {
		return true
	}
	if strings.TrimSpace(call.Error) != "" {
		return true
	}
	return call.StatusCode >= 400
}

func IsTerminalSuccessStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "success", "completed", "complete", "done", "finished", "ready", "ok":
		return true
	default:
		return false
	}
}

func IsTerminalFailureStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "failure", "error", "cancelled", "canceled", "expired", "timeout", "rejected", "incomplete":
		return true
	default:
		return false
	}
}
