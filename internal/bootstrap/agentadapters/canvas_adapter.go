package agentadapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	canvas "mfncanvas/internal/modules/canvas"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// CanvasAdapter 用不可变 CanvasDocumentService 实现 Agent CanvasPort / CanvasUnitPort / CanvasRunGuardPort / CanvasAccessPort。
// 文档服务零 Agent 依赖，先于 wireAgent 一次性不可变构造，彻底消除 canvas ↔ agent 双向指针回填。
type CanvasAdapter struct {
	Documents canvasapp.CanvasDocumentService
}

func withUserContext(ctx context.Context, userID string) context.Context {
	return userssvc.WithUser(ctx, usersdto.AuthUser(userprincipal.AuthUser{ID: userID}))
}

func (a CanvasAdapter) requireDocuments() (canvasapp.CanvasDocumentService, error) {
	if a.Documents.Store == nil {
		return canvasapp.CanvasDocumentService{}, errors.New("画布服务未配置")
	}
	return a.Documents, nil
}

// GetProject 读取当前用户指定画布的快照投影。
func (a CanvasAdapter) GetProject(ctx context.Context, userID, projectID string) (agentdto.CanvasProjectSnapshot, error) {
	docs, err := a.requireDocuments()
	if err != nil {
		return agentdto.CanvasProjectSnapshot{}, err
	}
	raw, meta, err := docs.CurrentUserCanvasProject(withUserContext(ctx, userID), projectID)
	if err != nil {
		return agentdto.CanvasProjectSnapshot{}, err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return agentdto.CanvasProjectSnapshot{}, errors.New("画布数据格式错误")
	}
	nodes := mapsFromAny(payload["nodes"])
	connections := mapsFromAny(payload["connections"])
	agentConfig, _ := payload["agentConfig"].(map[string]any)
	title, _ := payload["title"].(string)
	return agentdto.CanvasProjectSnapshot{
		ID: meta.ID, Title: title, Revision: meta.Revision,
		Nodes: nodes, Connections: connections, AgentConfig: agentConfig, Raw: payload,
	}, nil
}

// CheckProjectAccess 轻量校验画布归属与存在性（不装载画布正文），供周期性状态查询使用。
func (a CanvasAdapter) CheckProjectAccess(ctx context.Context, userID, projectID string) error {
	docs, err := a.requireDocuments()
	if err != nil {
		return err
	}
	return docs.CurrentUserCanvasProjectAccess(withUserContext(ctx, userID), projectID)
}

// ApplyOperations 提交 Agent 对画布文档的一批变更操作。
func (a CanvasAdapter) ApplyOperations(ctx context.Context, userID, projectID, mutationID string, baseRevision int64, operations []map[string]any) (agentdto.CanvasApplyResult, error) {
	docs, err := a.requireDocuments()
	if err != nil {
		return agentdto.CanvasApplyResult{}, err
	}
	req, err := buildCanvasOperationsRequest(mutationID, baseRevision, operations)
	if err != nil {
		return agentdto.CanvasApplyResult{}, err
	}
	result, err := docs.ApplyCanvasOperations(withUserContext(ctx, userID), projectID, req)
	if err != nil {
		return agentdto.CanvasApplyResult{}, err
	}
	return agentdto.CanvasApplyResult{Revision: result.Revision, MutationID: result.MutationID}, nil
}

// ApplyOperationsWithSnapshot 提交 Agent 画布变更并返回前后语义快照哈希与语义前像。
func (a CanvasAdapter) ApplyOperationsWithSnapshot(ctx context.Context, userID, projectID, mutationID string, baseRevision int64, operations []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	docs, err := a.requireDocuments()
	if err != nil {
		return agentdto.CanvasSemanticSnapshotResult{}, err
	}
	req, err := buildCanvasOperationsRequest(mutationID, baseRevision, operations)
	if err != nil {
		return agentdto.CanvasSemanticSnapshotResult{}, err
	}
	result, err := docs.ApplyCanvasOperationsWithSnapshot(withUserContext(ctx, userID), userID, projectID, req)
	if err != nil {
		return agentdto.CanvasSemanticSnapshotResult{}, err
	}
	return agentdto.CanvasSemanticSnapshotResult{
		Revision:              result.Revision,
		MutationID:            result.MutationID,
		Replayed:              result.Replayed,
		BeforeSnapshotHash:    result.BeforeSnapshotHash,
		AfterSnapshotHash:     result.AfterSnapshotHash,
		BeforeSemanticJSON:    result.BeforeSemanticJSON,
		BeforeSemanticOmitted: result.BeforeSemanticOmitted,
	}, nil
}

// UndoSemanticSnapshot 按双哈希 CAS 将画布语义内容原子回滚至指定前像快照（保留聊天/视口/UI 面板字段），
// 并将可选事务内守卫 checkBusyTx 适配透传到画布写锁事务内部，确保活跃 Agent 检查与回滚原子执行。
func (a CanvasAdapter) UndoSemanticSnapshot(
	ctx context.Context,
	userID, projectID, expectedHash, beforeHash, beforeSemanticJSON string,
	checkBusyTx func(unit any) error,
) (agentdto.CanvasSemanticUndoResult, error) {
	docs, err := a.requireDocuments()
	if err != nil {
		return agentdto.CanvasSemanticUndoResult{}, err
	}
	var checkTx func(tx *gorm.DB) error
	if checkBusyTx != nil {
		checkTx = func(tx *gorm.DB) error {
			return checkBusyTx(tx)
		}
	}
	result, err := docs.UndoCanvasSemanticSnapshot(withUserContext(ctx, userID), userID, projectID, expectedHash, beforeHash, beforeSemanticJSON, checkTx)
	if err != nil {
		return agentdto.CanvasSemanticUndoResult{}, err
	}
	return agentdto.CanvasSemanticUndoResult{
		Revision:            result.Revision,
		CurrentSnapshotHash: result.CurrentSnapshotHash,
		CreatedAt:           result.CreatedAt,
		UpdatedAt:           result.UpdatedAt,
	}, nil
}

// ApplyInUnit 在生成模块的本地事务中占用节点。复用画布版本、编辑租约、资源校验和收据，外层回滚时一起撤销。
// 调用方已在外层事务前持有账号存储配额锁；本入口不重复获取配额锁、不独立提交、不即时广播。
func (a CanvasAdapter) ApplyInUnit(ctx context.Context, unit any, userID, projectID, key string, revision int64, ops []map[string]any) error {
	docs, err := a.requireDocuments()
	if err != nil {
		return err
	}
	tx, ok := unit.(*gorm.DB)
	if !ok || tx == nil {
		return errors.New("缺失任务事务")
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return errors.New("节点占用必须在事务内")
	}
	req, err := buildCanvasOperationsRequest(key, revision, ops)
	if err != nil {
		return err
	}
	_, err = docs.ApplyCanvasOperationsInUnitTx(tx.WithContext(ctx), userID, projectID, req)
	return err
}

// buildCanvasOperationsRequest 直接把 Agent 构造的弱类型操作切片组装为强类型 CanvasOperationsRequest，
// 消除外层请求结构体的 Marshal → Unmarshal 整包往返。
func buildCanvasOperationsRequest(mutationID string, baseRevision int64, operations []map[string]any) (canvassvc.CanvasOperationsRequest, error) {
	typedOps := make([]document.Operation, 0, len(operations))
	for _, raw := range operations {
		op, err := canvasOperationFromMap(raw)
		if err != nil {
			return canvassvc.CanvasOperationsRequest{}, err
		}
		typedOps = append(typedOps, op)
	}
	return canvassvc.CanvasOperationsRequest{
		MutationID:   mutationID,
		BaseRevision: baseRevision,
		Operations:   typedOps,
	}, nil
}

func canvasOperationFromMap(raw map[string]any) (document.Operation, error) {
	var op document.Operation
	if raw == nil {
		return op, nil
	}
	op.Type, _ = raw["type"].(string)
	op.ID, _ = raw["id"].(string)
	op.Field, _ = raw["field"].(string)
	var err error
	if op.Value, err = encodeOptionalRaw(raw, "value"); err != nil {
		return op, err
	}
	if op.BeforeValue, err = encodeOptionalRaw(raw, "beforeValue"); err != nil {
		return op, err
	}
	if op.Node, err = encodeOptionalRaw(raw, "node"); err != nil {
		return op, err
	}
	if op.Connection, err = encodeOptionalRaw(raw, "connection"); err != nil {
		return op, err
	}
	if op.Expected, err = encodeOptionalRaw(raw, "expected"); err != nil {
		return op, err
	}
	if op.Project, err = encodeOptionalRaw(raw, "project"); err != nil {
		return op, err
	}
	if op.Patch, err = encodeRawMapField(raw, "patch"); err != nil {
		return op, err
	}
	if op.Before, err = encodeRawMapField(raw, "before"); err != nil {
		return op, err
	}
	return op, nil
}

func encodeOptionalRaw(src map[string]any, key string) (json.RawMessage, error) {
	val, exists := src[key]
	if !exists {
		return nil, nil
	}
	if val == nil {
		return json.RawMessage("null"), nil
	}
	if raw, ok := val.(json.RawMessage); ok {
		return raw, nil
	}
	encoded, err := json.Marshal(val)
	if err != nil {
		return nil, fmt.Errorf("编码画布操作字段 %s 失败: %w", key, err)
	}
	return encoded, nil
}

func encodeRawMapField(src map[string]any, key string) (map[string]json.RawMessage, error) {
	val, exists := src[key]
	if !exists || val == nil {
		return nil, nil
	}
	switch typed := val.(type) {
	case map[string]json.RawMessage:
		return typed, nil
	case map[string]any:
		out := make(map[string]json.RawMessage, len(typed))
		for k, item := range typed {
			if raw, ok := item.(json.RawMessage); ok {
				out[k] = raw
				continue
			}
			encoded, err := json.Marshal(item)
			if err != nil {
				return nil, fmt.Errorf("编码画布操作字段 %s.%s 失败: %w", key, k, err)
			}
			out[k] = encoded
		}
		return out, nil
	default:
		return nil, fmt.Errorf("画布操作字段 %s 必须是对象", key)
	}
}

// LockRunStart 在 Agent Run 创建事务内锁 owner 与画布并校验画布仍存在，
// 与画布删除事务的 owner→canvas 锁顺序一致，避免删除与 Agent 启动竞态。
func (a CanvasAdapter) LockRunStart(ctx context.Context, unit any, userID, projectID string) error {
	docs, err := a.requireDocuments()
	if err != nil {
		return err
	}
	tx, ok := unit.(*gorm.DB)
	if !ok || tx == nil {
		return errors.New("缺失 Run 启动事务")
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return errors.New("Run 启动校验必须在事务内")
	}
	return docs.LockCanvasForRunStartTx(tx.WithContext(ctx), userID, projectID)
}

// NotifyCommitted 在最外层事务提交后向实时房间广播画布失效通知。
func (a CanvasAdapter) NotifyCommitted(ctx context.Context, user, project string) {
	if a.Documents.Realtime == nil || a.Documents.OwnerKey == nil {
		return
	}
	owner, err := a.Documents.OwnerKey(withUserContext(ctx, user))
	if err == nil {
		a.Documents.Realtime.Changed(owner, project)
	}
}

// RenameProject 修改当前用户指定画布的标题。
func (a CanvasAdapter) RenameProject(ctx context.Context, userID, projectID, title string) error {
	docs, err := a.requireDocuments()
	if err != nil {
		return err
	}
	_, err = docs.RenameCanvasProject(withUserContext(ctx, userID), projectID, title)
	return err
}

func mapsFromAny(value any) []map[string]any {
	items, _ := value.([]any)
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			result = append(result, object)
		}
	}
	return result
}

// CanvasAgentActivityAdapter 仅做 DTO 适配，活跃/收尾判定与数据库查询全部归属 Agent 模块。
type CanvasAgentActivityAdapter struct {
	Agent *agentapp.Service
}

// Activity 查询单个画布是否存在活跃或待收尾的 Agent 活动。
func (a CanvasAgentActivityAdapter) Activity(ctx context.Context, ownerKey, canvasID string) (canvassvc.CanvasAgentActivityView, bool, error) {
	if a.Agent == nil {
		return canvassvc.CanvasAgentActivityView{}, false, errors.New("Agent 活动查询未配置")
	}
	view, found, err := a.Agent.ProjectActivity(ctx, ownerKey, canvasID)
	if err != nil || !found {
		return canvassvc.CanvasAgentActivityView{}, false, err
	}
	return canvassvc.CanvasAgentActivityView{
		RunID:          view.RunID,
		Status:         view.Status,
		CleanupPending: view.CleanupPending,
	}, true, nil
}

// Busy 在删除画布等高影响事务内重新检查活跃/收尾中的 Agent 活动。
func (a CanvasAgentActivityAdapter) Busy(tx *gorm.DB, ownerKey string, canvasIDs []string) (map[string]canvassvc.CanvasAgentActivityView, error) {
	if a.Agent == nil {
		return nil, errors.New("Agent 活动查询未配置")
	}
	var ctx context.Context
	if tx != nil && tx.Statement != nil && tx.Statement.Context != nil {
		ctx = tx.Statement.Context
	} else {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	items, err := a.Agent.BusyProjectsInTx(ctx, tx, ownerKey, canvasIDs)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	out := make(map[string]canvassvc.CanvasAgentActivityView, len(items))
	for id, view := range items {
		out[id] = canvassvc.CanvasAgentActivityView{
			RunID:          view.RunID,
			Status:         view.Status,
			CleanupPending: view.CleanupPending,
		}
	}
	return out, nil
}

// VideoAnalysisAdapter 只适配 Agent 视频分析端口到 canvas.VideoAnalyses：
// 来源解析、归属校验、解码、取帧与临时会话释放由 canvas 负责；分段、模型选择、预算和复查编排在 Agent 应用用例。
type VideoAnalysisAdapter struct {
	Videos *canvas.VideoAnalyses
}

// Start 解析视频来源并开启画布视频帧分析会话。
func (a VideoAnalysisAdapter) Start(ctx context.Context, userID string, source agentdto.VideoAnalysisSource) (agentdto.VideoAnalysisSession, error) {
	if a.Videos == nil {
		return agentdto.VideoAnalysisSession{}, errors.New("视频分析解码能力未就绪")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return agentdto.VideoAnalysisSession{}, err
		}
	}
	raw, err := canvas.ResolveCanvasVideoSource(source.StorageKey, source.URL)
	if err != nil {
		return agentdto.VideoAnalysisSession{}, canvasVideoAnalysisError(err)
	}
	analysis, err := a.Videos.Start(ctx, userID, nil, raw, nil)
	if err != nil {
		return agentdto.VideoAnalysisSession{}, canvasVideoAnalysisError(err)
	}
	return agentdto.VideoAnalysisSession{ID: analysis.ID, DurationMs: analysis.DurationMs}, nil
}

// Frames 按时间窗提取视频帧批次与继续游标。
func (a VideoAnalysisAdapter) Frames(ctx context.Context, userID, sessionID string, window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error) {
	if a.Videos == nil {
		return agentdto.VideoFrameBatch{}, errors.New("视频分析解码能力未就绪")
	}
	batch, err := a.Videos.Frames(ctx, userID, sessionID, canvas.CanvasVideoFrameWindow{
		StartMs: window.StartMs, EndMs: window.EndMs, Original: window.Original,
		Detailed: window.Detailed, PreviousFrameUs: window.PreviousFrameUs,
	})
	if err != nil {
		return agentdto.VideoFrameBatch{}, canvasVideoAnalysisError(err)
	}
	frames := make([]agentdto.VideoFrame, 0, len(batch.Frames))
	for _, item := range batch.Frames {
		frames = append(frames, agentdto.VideoFrame{
			TimestampMs: item.TimestampMs, JPEG: item.JPEG, Digest: item.Digest,
		})
	}
	return agentdto.VideoFrameBatch{Frames: frames, NextMs: batch.NextMs, LastFrameUs: batch.LastFrameUs}, nil
}

// End 释放视频分析会话及其临时解码资源。
func (a VideoAnalysisAdapter) End(userID, sessionID string) {
	if a.Videos != nil {
		a.Videos.End(userID, sessionID)
	}
}

// canvasVideoAnalysisError 把 canvas 视频会话错误收敛为稳定的业务错误原因；上下文错误保持原样供上层识别取消/超时。
func canvasVideoAnalysisError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		return err
	}
	switch {
	case errors.Is(err, canvas.ErrCanvasVideoInvalidSource), errors.Is(err, canvas.ErrCanvasVideoInvalidWindow):
		return kernel.BadRequest(err.Error())
	case errors.Is(err, canvas.ErrCanvasVideoSourceUnavailable):
		return kernel.NewBusinessError(kernel.ReasonCanvasVideoSourceUnavailable, canvas.ErrCanvasVideoSourceUnavailable.Error())
	case errors.Is(err, canvas.ErrCanvasVideoAnalysisNotFound):
		return kernel.NotFound(canvas.ErrCanvasVideoAnalysisNotFound.Error())
	case errors.Is(err, canvas.ErrCanvasVideoAnalysisBusy):
		appErr := kernel.NewBusinessError(kernel.ReasonCanvasVideoAnalysisBusy, canvas.ErrCanvasVideoAnalysisBusy.Error())
		appErr.Retryable = true
		return appErr
	case errors.Is(err, canvas.ErrCanvasVideoTooLarge):
		return kernel.NewBusinessError(kernel.ReasonCanvasVideoTooLarge, canvas.ErrCanvasVideoTooLarge.Error())
	case errors.Is(err, canvas.ErrCanvasVideoNoDecoder):
		return kernel.NewBusinessError(kernel.ReasonCanvasVideoNoDecoder, canvas.ErrCanvasVideoNoDecoder.Error())
	default:
		return kernel.NewBusinessError(kernel.ReasonCanvasVideoExtractionFailed, "视频无法读取或取帧失败")
	}
}
