package agentadapters

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	generation "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/userprincipal"
)

var _ agentdto.ActiveTaskBudgetPort = MediaAdapter{}

// MediaAdapter 用 generation 模块公开任务能力实现媒体生成、状态查询与并发预算端口。
// 媒体输入规范构造与视频 operation 推导已归位 generation/service，本适配器仅做薄转换。
type MediaAdapter struct {
	Generation generationapp.Service
}

// QuoteMedia 为单次媒体生成任务计算冻结报价。
func (a MediaAdapter) QuoteMedia(ctx context.Context, req agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	cmd, err := mediaTaskCreateRequest(req)
	if err != nil {
		return agentdto.MediaPrice{}, err
	}
	quote, err := a.Generation.WithContext(ctx).QuoteTask(ctx, userprincipal.Actor{ID: req.UserID}, cmd)
	if err != nil {
		return agentdto.MediaPrice{}, err
	}
	return mediaPriceFromTaskPrice(quote), nil
}

// CreateAndWaitTask 只等待业务建单事务提交，不阻塞等待上游渲染终态；
// 运行中的任务由 Agent 恢复 worker 与画布任务同步继续观察并补写结果，避免审批请求被长视频超时取消。
func (a MediaAdapter) CreateAndWaitTask(ctx context.Context, req agentdto.MediaTaskRequest, onTaskCreated func(string)) (agentdto.MediaTaskResult, error) {
	if req.Price == nil {
		return agentdto.MediaTaskResult{}, errors.New("缺少单次报价授权")
	}
	if req.Consume == nil {
		return agentdto.MediaTaskResult{}, errors.New("缺少审批授权")
	}
	createReq, err := mediaTaskCreateRequest(req)
	if err != nil {
		return agentdto.MediaTaskResult{}, err
	}
	created, err := a.Generation.WithContext(ctx).CreateQuotedTask(ctx, userprincipal.Actor{ID: req.UserID}, createReq, taskPriceFromMediaPrice(*req.Price), func(tx *gorm.DB) error {
		return req.Consume(tx)
	}, req.AfterCommit)
	if err != nil {
		if ctx.Err() != nil {
			return agentdto.MediaTaskResult{}, ctx.Err()
		}
		return agentdto.MediaTaskResult{}, err
	}
	if created == nil || created.Task.ID == "" {
		return agentdto.MediaTaskResult{Status: "failed", ErrorCode: "task_create_failed", Error: "生成任务未返回任务 ID"}, nil
	}
	if onTaskCreated != nil {
		onTaskCreated(created.Task.ID)
	}
	return buildMediaTaskResult(created.Task.ID, created.Task), nil
}

// AgentMediaTaskID 查询 Agent 媒体尝试对应的任务 ID。
func (a MediaAdapter) AgentMediaTaskID(ctx context.Context, userID, projectID, nodeID, attemptID string) (string, error) {
	return a.Generation.WithContext(ctx).AgentMediaTaskID(ctx, userID, projectID, nodeID, attemptID)
}

// GetTask 读取单个媒体生成任务摘要与产物。
func (a MediaAdapter) GetTask(ctx context.Context, userID, taskID string) (agentdto.MediaTaskResult, error) {
	result, err := a.Generation.WithContext(ctx).GetTask(ctx, userprincipal.Actor{ID: userID}, taskID)
	if err != nil {
		return agentdto.MediaTaskResult{}, err
	}
	if result == nil {
		return agentdto.MediaTaskResult{}, errors.New("任务不存在")
	}
	return buildMediaTaskResult(result.Task.ID, result.Task), nil
}

// ActiveTaskCount 返回指定用户当前在途（queued/running）媒体生成任务数，供 Agent 批量并发流控使用。
func (a MediaAdapter) ActiveTaskCount(ctx context.Context, userID string) (int64, error) {
	return a.Generation.WithContext(ctx).ActiveMediaTaskCount(ctx, userID)
}

// ActiveTaskLimit 返回系统单实例媒体任务并发上限。
func (a MediaAdapter) ActiveTaskLimit(ctx context.Context) (int, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
	}
	return generation.MaxConcurrentTasks, nil
}

func mediaTaskCreateRequest(req agentdto.MediaTaskRequest) (generationsvc.CreateTaskRequest, error) {
	return generationsvc.BuildAgentMediaTaskRequest(generationsvc.AgentMediaCommandInput{
		RunID: req.RunID, ProjectID: req.ProjectID, NodeID: req.NodeID,
		Mode: req.Mode, TaskType: req.TaskType, Operation: req.Operation, Prompt: req.Prompt,
		Selection: generationsvc.AgentMediaModelSelection{
			LogicalModelID: req.Selection.LogicalModelID,
			ChannelID:      req.Selection.ChannelID,
			ModelKey:       req.Selection.ModelKey,
		},
		Options:            req.Options,
		ReferenceImages:    toGenerationMediaRefs(req.ReferenceImages),
		ReferenceVideos:    toGenerationMediaRefs(req.ReferenceVideos),
		ReferenceAudios:    toGenerationMediaRefs(req.ReferenceAudios),
		ClientTaskID:       req.ClientTaskID,
		IdempotencyKey:     req.IdempotencyKey,
		AgentTurnID:        req.AgentTurnID,
		MaxCredits:         req.MaxCredits,
		MaxGenerationTasks: req.MaxGenerationTasks,
		MaxVideoSeconds:    req.MaxVideoSeconds,
	})
}

func toGenerationMediaRefs(refs []agentdto.MediaRefInfo) []generationsvc.AgentMediaRef {
	if len(refs) == 0 {
		return nil
	}
	out := make([]generationsvc.AgentMediaRef, len(refs))
	for i, ref := range refs {
		out[i] = generationsvc.AgentMediaRef{
			StorageKey: ref.StorageKey, URL: ref.URL, MimeType: ref.MimeType, Role: ref.Role,
		}
	}
	return out
}

func mediaPriceFromTaskPrice(quote generationapp.TaskPrice) agentdto.MediaPrice {
	return agentdto.MediaPrice{
		Amount: quote.Amount, ReservedAmount: quote.ReservedAmount, AuthorizedHoldLimit: quote.AuthorizedHoldLimit,
		ChargeLimit: quote.ChargeLimit, BillingMode: quote.BillingMode,
		Free:     strings.EqualFold(strings.TrimSpace(quote.BillingMode), "free"),
		Quantity: quote.Quantity, BusinessQuantity: quote.BusinessQuantity, ExpiresAt: quote.ExpiresAt,
		Tier: quote.Tier, Version: quote.Version, Channel: quote.Channel, Model: quote.Model,
		PricePolicy: quote.PricePolicy, LogicalModelID: quote.LogicalModelID, LogicalModelRevisionID: quote.LogicalModelRevisionID,
	}
}

func taskPriceFromMediaPrice(price agentdto.MediaPrice) generationapp.TaskPrice {
	return generationapp.TaskPrice{
		Amount: price.Amount, ReservedAmount: price.ReservedAmount, AuthorizedHoldLimit: price.AuthorizedHoldLimit,
		ChargeLimit: price.ChargeLimit, BillingMode: price.BillingMode, Quantity: price.Quantity,
		BusinessQuantity: price.BusinessQuantity, ExpiresAt: price.ExpiresAt,
		Tier: price.Tier, Version: price.Version, Channel: price.Channel, Model: price.Model,
		PricePolicy: price.PricePolicy, LogicalModelID: price.LogicalModelID, LogicalModelRevisionID: price.LogicalModelRevisionID,
	}
}

func buildMediaTaskResult(taskID string, summary generationsvc.TaskSummary) agentdto.MediaTaskResult {
	result := agentdto.MediaTaskResult{
		TaskID: taskID, Status: string(summary.Status), Stage: summary.MediaStage,
		Progress: summary.Progress, CanRecoverMedia: summary.CanRecoverMedia,
		Text: summary.Text, Result: parseJSONMap(summary.ResultJSON), Error: summary.Error,
		TaskFacts: toMap(summary.TaskFacts), Billing: toMap(summary.Billing),
	}
	if result.Stage == "" {
		result.Stage = summary.Stage
	}
	if strings.EqualFold(string(summary.Status), "failed") {
		if summary.TaskFacts != nil && summary.TaskFacts.Code != "" {
			result.ErrorCode = summary.TaskFacts.Code
		} else {
			result.ErrorCode = "generation_failed"
		}
	}
	if strings.EqualFold(string(summary.Status), "cancelled") {
		result.ErrorCode = "cancelled"
	}
	return result
}

func parseJSONMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out map[string]any
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

func toMap(value any) map[string]any {
	raw, err := json.Marshal(value)
	var out map[string]any
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}
