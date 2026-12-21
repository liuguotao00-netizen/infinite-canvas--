package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
)

const billingQueryTimeout = 45 * time.Second

// billingTaskQuerier 按 ExecutionKind 把账单查单分派到 generation 或 workflows，网络调用发生在账单事务外。
type billingTaskQuerier struct {
	generation generationapp.Service
	workflows  workflowsapp.Service
}

func newBillingTaskQuerier(generation generationapp.Service, workflows workflowsapp.Service) billingsvc.TaskExecutorQuerier {
	return billingTaskQuerier{generation: generation, workflows: workflows}
}

func (q billingTaskQuerier) QueryTask(ctx context.Context, req billingsvc.TaskExecutorQueryRequest) (billingsvc.TaskExecutorQueryResult, error) {
	query := generationsvc.TaskQueryRequest{
		TaskID: req.TaskID, UserID: req.UserID, ExecutionKind: req.ExecutionKind,
		ProviderRequestID: req.ProviderRequestID, BillingOrderID: req.BillingOrderID,
	}
	kind := strings.TrimSpace(req.ExecutionKind)
	var (
		result generationsvc.TaskQueryResult
		err    error
	)
	switch kind {
	case generationdto.ExecutionKindWorkflow, generationdto.ExecutionKindAgentDraft:
		result, err = q.workflows.QueryBillingTask(ctx, query)
	default:
		result, err = q.generation.QueryBillingTask(ctx, query)
	}
	if err != nil {
		return billingsvc.TaskExecutorQueryResult{Kind: billingsvc.TaskQueryFailed, Message: "任务查单失败"}, nil
	}
	return mapTaskQueryResult(result), nil
}

func mapTaskQueryResult(result generationsvc.TaskQueryResult) billingsvc.TaskExecutorQueryResult {
	return billingsvc.TaskExecutorQueryResult{
		Kind: result.Kind, Status: result.Status, ProviderRequestID: result.ProviderRequestID,
		Evidence: decodeBillingEvidence(result.Evidence), Message: result.Message,
	}
}

func decodeBillingEvidence(evidence generationsvc.TaskQueryEvidence) billingdto.SettlementEvidence {
	raw, err := json.Marshal(evidence)
	if err != nil {
		return billingdto.SettlementEvidence{}
	}
	return billingdto.DecodeSettlementEvidence(string(raw))
}

func billingQueryContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), billingQueryTimeout)
}
