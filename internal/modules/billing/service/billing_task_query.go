package service

import (
	"context"
	"strings"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

const (
	TaskQueryNoExecutor   = "no_executor"
	TaskQueryUnsupported  = "unsupported"
	TaskQueryUnauthorized = "unauthorized"
	TaskQueryPending      = "pending"
	TaskQueryFailed       = "query_failed"
	TaskQueryTerminal     = "terminal"
)

// TaskExecutorQueryRequest 是账单核查向任务执行器发起的只读查单请求。
type TaskExecutorQueryRequest struct {
	TaskID            string
	UserID            string
	ExecutionKind     string
	ProviderRequestID string
	BillingOrderID    string
}

// TaskExecutorQueryResult 是执行器查单结果。Kind 必须明确区分无执行器、不支持、无权、未决与终态。
type TaskExecutorQueryResult struct {
	Kind              string
	Status            string
	ProviderRequestID string
	Evidence          billingdto.SettlementEvidence
	Message           string
}

// TaskExecutorQuerier 由主代理注入 generation/workflows 查单实现。网络调用必须在账单事务外完成。
type TaskExecutorQuerier interface {
	QueryTask(ctx context.Context, req TaskExecutorQueryRequest) (TaskExecutorQueryResult, error)
}

func queryKindMessage(kind, fallback string) string {
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	switch kind {
	case TaskQueryNoExecutor:
		return "未接入任务执行器查单，仅按已落库任务状态与证据核查"
	case TaskQueryUnsupported:
		return "当前任务执行器不支持查单，未改账"
	case TaskQueryUnauthorized:
		return "无权查询上游任务，未改账"
	case TaskQueryPending:
		return "上游任务状态未决，已记录核查，未改账"
	case TaskQueryFailed:
		return "任务查单失败，结果未知，未改账"
	default:
		return ""
	}
}

func queryResultTerminal(result TaskExecutorQueryResult) bool {
	return result.Kind == TaskQueryTerminal && taskIsTerminal(result.Status)
}

// queryFailureSafeToFinalize 仅在查单证据足以判定失败/取消资金动作时进入状态机；证据不足不得猜退款。
func queryFailureSafeToFinalize(evidence billingdto.SettlementEvidence) bool {
	if evidence.ResultPersistenceFailed || evidence.UpstreamSucceeded || evidence.MediaRecovery || evidence.Delivered || evidence.ProviderSubmitted {
		return true
	}
	if evidence.UpstreamFailed {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(evidence.SubmissionOutcome)) {
	case billingdto.SubmissionOutcomeNotSubmitted, billingdto.SubmissionOutcomeAccepted, billingdto.SubmissionOutcomeUnknown:
		return true
	}
	return false
}
