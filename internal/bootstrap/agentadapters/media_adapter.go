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
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/userprincipal"
)

var (
	_ agentdto.ActiveTaskBudgetPort = MediaAdapter{}
	_ agentdto.MediaAssetPort       = MediaAdapter{}
)

// MediaAdapter 用 generation 与 users 模块公开能力实现媒体生成、状态查询、并发预算与素材库幂等登记端口。
// 媒体输入规范构造与视频 operation 推导已归位 generation/service，本适配器仅做薄转换。
type MediaAdapter struct {
	Generation generationapp.Service
	Users      usersapp.Service
}

// buildGeneratedMediaAssetPayload 构造与前端 parseAssetRecord 严格一致的媒体素材载荷，
// 保证通过 /api/v1/assets/batch 回读时 100% 通过前端合同校验，不会因缺字段被静默丢弃。
func buildGeneratedMediaAssetPayload(req agentdto.MediaAssetRequest) (map[string]any, error) {
	storageKey := strings.TrimSpace(req.StorageKey)
	if !strings.HasPrefix(storageKey, "resource:") {
		return nil, nil
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind != "image" && kind != "video" && kind != "audio" {
		return nil, errors.New("不支持的媒体素材类型")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		switch kind {
		case "video":
			title = "AI 生成视频"
		case "audio":
			title = "AI 生成音频"
		default:
			title = "AI 生成图片"
		}
	}
	contentURL := strings.TrimSpace(req.ContentURL)
	if contentURL == "" {
		resourceID := strings.TrimPrefix(storageKey, "resource:")
		contentURL = "/api/resources/" + resourceID + "/file"
	}
	mimeType := normalizeGeneratedAssetMimeType(kind, req.MimeType)
	bytesVal := req.Bytes
	if bytesVal < 0 {
		bytesVal = 0
	}
	dataField := map[string]any{
		"storageKey": storageKey,
		"bytes":      bytesVal,
		"mimeType":   mimeType,
	}
	coverURL := ""
	switch kind {
	case "image":
		width := req.Width
		if width <= 0 {
			width = 1024
		}
		height := req.Height
		if height <= 0 {
			height = 1024
		}
		dataField["dataUrl"] = contentURL
		dataField["width"] = width
		dataField["height"] = height
		coverURL = contentURL
	case "video":
		width := req.Width
		if width < 0 {
			width = 0
		}
		height := req.Height
		if height < 0 {
			height = 0
		}
		dataField["url"] = contentURL
		dataField["width"] = width
		dataField["height"] = height
		if req.DurationMs > 0 {
			dataField["durationMs"] = req.DurationMs
		}
	case "audio":
		dataField["url"] = contentURL
		if req.DurationMs > 0 {
			dataField["durationMs"] = req.DurationMs
		}
	}
	metadata := map[string]any{
		"resourceKey": storageKey,
		"source":      "agent",
	}
	if strings.TrimSpace(req.TaskID) != "" {
		metadata["taskId"] = strings.TrimSpace(req.TaskID)
		metadata["outputIndex"] = 0
	}
	return map[string]any{
		"kind":     kind,
		"title":    title,
		"coverUrl": coverURL,
		"tags":     []string{"生成"},
		"category": "material",
		"source":   "生成任务",
		"status":   usersdto.AssetStatusConfirmed,
		"data":     dataField,
		"metadata": metadata,
	}, nil
}

func normalizeGeneratedAssetMimeType(kind, raw string) string {
	mimeType := strings.ToLower(strings.TrimSpace(raw))
	if mimeType != "" && !strings.HasSuffix(mimeType, "/*") &&
		(mimeType == "application/octet-stream" || strings.HasPrefix(mimeType, kind+"/")) {
		return mimeType
	}
	switch kind {
	case "video":
		return "video/mp4"
	case "audio":
		return "audio/mpeg"
	default:
		return "image/png"
	}
}

// EnsureGeneratedMediaAsset 在 Agent 媒体终态写回画布前，经 usersApp 唯一权威入口幂等登记用户素材并返回权威 assetId。
// 底层 UpsertCurrentAssetJSON 内部自带配额锁外置、owner 锁与按 AssetRegistrationIdentity 去重，重复调用零副产物。
func (a MediaAdapter) EnsureGeneratedMediaAsset(ctx context.Context, req agentdto.MediaAssetRequest) (string, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	payload, err := buildGeneratedMediaAssetPayload(req)
	if err != nil || payload == nil {
		return "", err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	asset, err := a.Users.UpsertCurrentAssetJSON(usersdto.AuthUser(userprincipal.AuthUser{ID: req.UserID}), "", raw)
	if err != nil {
		return "", err
	}
	if asset == nil || strings.TrimSpace(asset.ID) == "" {
		return "", errors.New("素材登记未返回有效 ID")
	}
	return asset.ID, nil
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
