package bootstrap

import (
	"context"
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
		return billingsvc.TaskExecutorQueryResult{}, err
	}
	return mapTaskQueryResult(result), nil
}

func mapTaskQueryResult(result generationsvc.TaskQueryResult) billingsvc.TaskExecutorQueryResult {
	return billingsvc.TaskExecutorQueryResult{
		Kind: result.Kind, Status: result.Status, ProviderRequestID: result.ProviderRequestID,
		Evidence: settlementEvidenceFromQuery(result.Evidence), Message: result.Message,
	}
}

// settlementEvidenceFromQuery 直接将同构的任务查单证据转换为计费结算证据，消除 JSON Marshal/Unmarshal 往返。
func settlementEvidenceFromQuery(ev generationsvc.TaskQueryEvidence) billingdto.SettlementEvidence {
	var tokenUsage *billingdto.SettlementTokenUsage
	if ev.TokenUsage != nil {
		tokenUsage = &billingdto.SettlementTokenUsage{
			InputTokens:      ev.TokenUsage.InputTokens,
			OutputTokens:     ev.TokenUsage.OutputTokens,
			CachedTokens:     ev.TokenUsage.CachedTokens,
			CacheWriteTokens: ev.TokenUsage.CacheWriteTokens,
			Available:        ev.TokenUsage.Available,
			Source:           ev.TokenUsage.Source,
			Error:            ev.TokenUsage.Error,
		}
	}
	return billingdto.SettlementEvidence{
		TaskType:                ev.TaskType,
		ModelKey:                ev.ModelKey,
		ChannelID:               ev.ChannelID,
		Capability:              ev.Capability,
		BillingMode:             ev.BillingMode,
		ProviderRequestID:       ev.ProviderRequestID,
		TokenUsage:              tokenUsage,
		AudioDurationMs:         ev.AudioDurationMs,
		AudioEvidenceSource:     ev.AudioEvidenceSource,
		AudioEvidenceError:      ev.AudioEvidenceError,
		VideoSeconds:            ev.VideoSeconds,
		ReferenceVideoSeconds:   ev.ReferenceVideoSeconds,
		SubmissionOutcome:       ev.SubmissionOutcome,
		UpstreamSucceeded:       ev.UpstreamSucceeded,
		UpstreamFailed:          ev.UpstreamFailed,
		ResultPersistenceFailed: ev.ResultPersistenceFailed,
		MediaRecovery:           ev.MediaRecovery,
		Delivered:               ev.Delivered,
		ProviderSubmitted:       ev.ProviderSubmitted,
		TextStreamDegraded:      ev.TextStreamDegraded,
		Summary:                 ev.Summary,
		RecordedAt:              ev.RecordedAt,
	}
}

func billingQueryContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, billingQueryTimeout)
}
