package mediabatch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// PreparedControl 封装 media_batch_control 事务外校验与画布操作完成后的待提交变更，
// 供编排层把批次 DB 更新与 WaitingCall 创建放进同一个数据库事务原子提交，
// 彻底杜绝“批次先变 running 被他实例抢跑、此时 WaitingCall 尚未落库”的竞态，并严守画布→Run 锁序。
type PreparedControl struct {
	Action       string
	Batch        *agentmodel.MediaBatch
	Items        []BatchItem
	Changed      []BatchItem
	NextPhase    string
	Updates      map[string]any
	CreatedNodes []string
	Message      string
	FullProgress bool
	ShouldStart  bool
	DirectDone   bool
}

// Control 实现 media_batch_control 工具的四种动作（独立提交版，供测试及无需同事务建 WaitingCall 的路径使用）：
//   - status：返回当前批次进度与条目状态汇总；
//   - cancel：立即取消全部 pending 条目（保留已 submitting/submitted 条目静默回写）；
//   - continue：在 canary_done 后放行剩余条目进入 running 并发执行（返回 ShouldStartRunner=true，不内部启动 Runner）；
//   - retry：在已批准重试额度内重跑指定条目——失败无产物节点原位重置草稿；
//     已成功节点保留原成品并在旁边自动布局创建新重试节点且复制全部入边，绝不覆盖原成品（返回 ShouldStartRunner=true）。
func (s *Service) Control(ctx context.Context, input ControlInput) (*ControlResult, error) {
	prepared, err := s.PrepareControl(ctx, input)
	if err != nil {
		return nil, err
	}
	res, err := s.CommitControl(ctx, s.store, prepared)
	if err != nil {
		return nil, err
	}
	s.AfterCommitControl(ctx, prepared)
	return res, nil
}

// PrepareControl 在数据库事务外校验批控参数，并在 retry 时先完成画布节点创建/重置操作（遵循画布→Agent 锁序）。
func (s *Service) PrepareControl(ctx context.Context, input ControlInput) (*PreparedControl, error) {
	if s.store == nil {
		return nil, kernel.NewAppError(503, "批量媒体服务尚未就绪")
	}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	switch action {
	case "status", "cancel", "continue", "retry":
	default:
		return nil, kernel.BadRequest("action 必须为 status、cancel、continue 或 retry")
	}

	batch, err := s.resolveBatchForControl(ctx, input)
	if err != nil {
		return nil, err
	}
	items, err := DecodeItems(batch.ItemsJSON)
	if err != nil {
		return nil, err
	}

	switch action {
	case "status":
		return &PreparedControl{
			Action:  "status",
			Batch:   batch,
			Items:   items,
			Message: "已返回最新批次进度",
		}, nil
	case "cancel":
		return s.prepareControlCancel(batch, items)
	case "continue":
		return s.prepareControlContinue(batch, items)
	case "retry":
		return s.prepareControlRetry(ctx, input, batch, items)
	default:
		return nil, kernel.BadRequest("不支持的控制动作")
	}
}

// CommitControl 在调用方提供的 Store（可为事务内 txStore）上原子提交批次 CAS 状态变更，
// 绝不在内部启动 Runner，返回 ShouldStartRunner 由调用方在事务提交后显式启动。
func (s *Service) CommitControl(ctx context.Context, store Store, prepared *PreparedControl) (*ControlResult, error) {
	if prepared == nil || prepared.Batch == nil {
		return nil, kernel.BadRequest("缺少待提交的批控变更")
	}
	if store == nil {
		store = s.store
	}
	if len(prepared.Updates) > 0 {
		ok, err := store.UpdateMediaBatchCAS(ctx, prepared.Batch.ID, prepared.Batch.Revision, prepared.Updates)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, kernel.Conflict("批次状态已变化，请重试")
		}
		prepared.Batch.Phase = prepared.NextPhase
		if encoded, ok := prepared.Updates["items_json"].(string); ok {
			prepared.Batch.ItemsJSON = encoded
		}
		prepared.Batch.Revision++
	}
	res := buildControlResult(prepared.Batch, prepared.Items, prepared.CreatedNodes, prepared.Message)
	res.ShouldStartRunner = prepared.ShouldStart
	return res, nil
}

// AfterCommitControl 在数据库事务提交后推送进度事件；若 cancel 直接落 done，同步收敛关联审批卡 ActionAttempt。
func (s *Service) AfterCommitControl(ctx context.Context, prepared *PreparedControl) {
	if prepared == nil || prepared.Batch == nil || len(prepared.Updates) == 0 {
		return
	}
	if prepared.DirectDone {
		s.runner.finishBatchApprovalOrHook(ctx, prepared.Batch, prepared.Items)
	}
	if s.hooks.EmitProgress != nil {
		if prepared.FullProgress {
			s.hooks.EmitProgress(ctx, prepared.Batch.RunID, BuildProgressPayload(prepared.Batch, prepared.Items))
		} else if len(prepared.Changed) > 0 {
			s.hooks.EmitProgress(ctx, prepared.Batch.RunID, BuildDeltaProgressPayload(prepared.Batch, len(prepared.Items), prepared.Changed...))
		}
	}
}

func (s *Service) resolveBatchForControl(ctx context.Context, input ControlInput) (*agentmodel.MediaBatch, error) {
	var batch *agentmodel.MediaBatch
	var found bool
	var err error
	if id := strings.TrimSpace(input.BatchID); id != "" {
		batch, found, err = s.store.GetMediaBatch(ctx, id)
	} else if runID := strings.TrimSpace(input.RunID); runID != "" {
		batch, found, err = s.store.LatestMediaBatchByRun(ctx, runID)
	}
	if err != nil {
		return nil, err
	}
	if !found || batch == nil {
		return nil, kernel.NotFound("未找到可控制的批量媒体任务")
	}
	if strings.TrimSpace(input.UserID) != "" && batch.UserID != strings.TrimSpace(input.UserID) {
		return nil, kernel.Forbidden("无权操作该批量媒体任务")
	}
	if strings.TrimSpace(input.ProjectID) != "" && batch.ProjectID != strings.TrimSpace(input.ProjectID) {
		return nil, kernel.Forbidden("批量媒体任务不属于当前画布")
	}
	return batch, nil
}

func (s *Service) prepareControlCancel(batch *agentmodel.MediaBatch, items []BatchItem) (*PreparedControl, error) {
	if batch.Phase == agentdto.MediaBatchPhaseDone {
		return &PreparedControl{
			Action:  "cancel",
			Batch:   batch,
			Items:   items,
			Message: "批次已结束",
		}, nil
	}
	now := time.Now().UTC()
	inFlight := 0
	changed := make([]BatchItem, 0)
	for i := range items {
		switch items[i].Status {
		case agentdto.MediaBatchItemPending:
			items[i].Status = agentdto.MediaBatchItemCancelled
			items[i].NextRetryAt = nil
			items[i].UpdatedAt = now
			changed = append(changed, items[i])
		case agentdto.MediaBatchItemSubmitting, agentdto.MediaBatchItemSubmitted:
			inFlight++
		}
	}
	nextPhase := batch.Phase
	if inFlight == 0 {
		nextPhase = agentdto.MediaBatchPhaseDone
	}
	encoded, err := EncodeItems(items)
	if err != nil {
		return nil, err
	}
	msg := "已取消尚未提交的条目"
	if inFlight > 0 {
		msg = fmt.Sprintf("已取消未提交条目，其余 %d 条在途任务将继续回写画布", inFlight)
	}
	return &PreparedControl{
		Action:       "cancel",
		Batch:        batch,
		Items:        items,
		Changed:      changed,
		NextPhase:    nextPhase,
		FullProgress: nextPhase == agentdto.MediaBatchPhaseDone,
		DirectDone:   nextPhase == agentdto.MediaBatchPhaseDone,
		Message:      msg,
		Updates: map[string]any{
			"phase":      nextPhase,
			"items_json": encoded,
			"updated_at": now,
		},
	}, nil
}

func (s *Service) prepareControlContinue(batch *agentmodel.MediaBatch, items []BatchItem) (*PreparedControl, error) {
	if batch.Phase != agentdto.MediaBatchPhaseCanaryDone {
		return nil, kernel.BadRequest("仅 canary_done 状态的批次允许 continue 放行")
	}
	now := time.Now().UTC()
	return &PreparedControl{
		Action:       "continue",
		Batch:        batch,
		Items:        items,
		NextPhase:    agentdto.MediaBatchPhaseRunning,
		FullProgress: true,
		ShouldStart:  true,
		Message:      "已放行剩余条目并发生成",
		Updates: map[string]any{
			"phase":      agentdto.MediaBatchPhaseRunning,
			"updated_at": now,
		},
	}, nil
}

func (s *Service) prepareControlRetry(ctx context.Context, input ControlInput, batch *agentmodel.MediaBatch, items []BatchItem) (*PreparedControl, error) {
	if batch.Phase == agentdto.MediaBatchPhaseApproval {
		return nil, kernel.BadRequest("批次尚未批准，不能重试")
	}
	if len(input.Items) == 0 {
		return nil, kernel.BadRequest("retry 动作必须指定至少一条 items")
	}
	if s.canvas == nil {
		return nil, kernel.NewAppError(503, "画布服务尚未就绪")
	}
	project, err := s.canvas.GetProject(ctx, batch.UserID, batch.ProjectID)
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[string]map[string]any, len(project.Nodes))
	layoutNodes := make([]agentservice.LayoutNode, 0, len(project.Nodes))
	for _, n := range project.Nodes {
		id := stringVal(n["id"])
		if id == "" {
			continue
		}
		nodeByID[id] = n
		layoutNodes = append(layoutNodes, toLayoutNode(n))
	}

	targetIndexes := make([]int, 0, len(input.Items))
	promptOverrides := make(map[int]string, len(input.Items))
	seenIdx := make(map[int]bool, len(input.Items))
	for _, reqItem := range input.Items {
		idx, locateErr := locateBatchItem(items, reqItem)
		if locateErr != nil {
			return nil, locateErr
		}
		if seenIdx[idx] {
			continue
		}
		seenIdx[idx] = true
		it := items[idx]
		if it.Status == agentdto.MediaBatchItemSubmitting || it.Status == agentdto.MediaBatchItemSubmitted || it.Status == agentdto.MediaBatchItemPending {
			return nil, kernel.BadRequest(fmt.Sprintf("条目 %d（%s）正在排队或在途中，无需重试", it.Index, it.NodeID))
		}
		if it.RetryCount >= batch.MaxRetries {
			return nil, kernel.BadRequest(fmt.Sprintf("条目 %d（%s）已达本批免审重试上限（%d 次）", it.Index, it.NodeID, batch.MaxRetries))
		}
		targetIndexes = append(targetIndexes, idx)
		if p := strings.TrimSpace(reqItem.Prompt); p != "" {
			promptOverrides[idx] = p
		}
	}

	canvasCenter := agentservice.CanvasCenterFromProject(project.Raw, project.Nodes)
	canvasOps := make([]map[string]any, 0, len(targetIndexes)*2)
	createdNodes := make([]string, 0)
	now := time.Now().UTC()
	changed := make([]BatchItem, 0, len(targetIndexes))

	for _, idx := range targetIndexes {
		it := &items[idx]
		nextPrompt := it.Prompt
		if p, ok := promptOverrides[idx]; ok {
			nextPrompt = p
		}
		origNode := nodeByID[it.NodeID]
		if it.Status == agentdto.MediaBatchItemSucceeded || nodeHasFinishedArtifact(origNode) {
			// 已成功节点：绝不覆盖原成品，在旁边自动布局创建同类型重试节点并复制原节点全部入边。
			newNodeID := "node-" + uuid.NewString()[:12]
			size := agentservice.NodeSize(batch.Mode)
			center := agentservice.NextNodeCenter(layoutNodes, []string{it.NodeID}, batch.Mode, &size, canvasCenter)
			left, top := center.X-size.Width/2, center.Y-size.Height/2
			title := it.Title
			if title == "" {
				title = "重试节点"
			} else if !strings.Contains(title, "重试") {
				title = fmt.Sprintf("%s（重试 %d）", title, it.RetryCount+1)
			}
			newNode := map[string]any{
				"id":       newNodeID,
				"type":     batch.Mode,
				"title":    title,
				"position": map[string]any{"x": left, "y": top},
				"width":    size.Width,
				"height":   size.Height,
				"metadata": agentservice.BuildMediaPlaceholderMetadata(batch.Mode, nextPrompt, CleanMediaOptions(it.Options), it.Selection, nodeByID, it.SourceNodeIDs, len(it.ReferenceImages) > 0),
			}
			canvasOps = append(canvasOps, map[string]any{
				"type": "create_node",
				"node": newNode,
			})
			// 复制原节点的全部入边连接到新重试节点。
			for _, conn := range project.Connections {
				if stringVal(conn["toNodeId"]) != it.NodeID {
					continue
				}
				fromID := stringVal(conn["fromNodeId"])
				if fromID == "" {
					continue
				}
				newConn := map[string]any{
					"id":         "conn-" + uuid.NewString()[:12],
					"fromNodeId": fromID,
					"toNodeId":   newNodeID,
				}
				if role := stringVal(conn["role"]); role != "" {
					newConn["role"] = role
				}
				canvasOps = append(canvasOps, map[string]any{
					"type":       "create_connection",
					"connection": newConn,
				})
			}
			layoutNodes = append(layoutNodes, agentservice.LayoutNode{
				ID: newNodeID, Type: batch.Mode, X: left, Y: top, Width: size.Width, Height: size.Height,
			})
			createdNodes = append(createdNodes, newNodeID)
			it.NodeID = newNodeID
			it.Title = title
		} else {
			// 失败且无产物节点：按真实画布协议原位重置草稿（patch_node 强制带完整 before 与 metadata.* 路径）。
			origMeta := nodeMeta(origNode)
			patch := map[string]any{
				"metadata.status":       "idle",
				"metadata.errorDetails": nil,
				"metadata.taskId":       nil,
				"metadata.clientTaskId": nil,
				"metadata.prompt":       nextPrompt,
			}
			before := map[string]any{
				"metadata.status":       existingMetaVal(origMeta, "status"),
				"metadata.errorDetails": existingMetaVal(origMeta, "errorDetails"),
				"metadata.taskId":       existingMetaVal(origMeta, "taskId"),
				"metadata.clientTaskId": existingMetaVal(origMeta, "clientTaskId"),
				"metadata.prompt":       existingMetaVal(origMeta, "prompt"),
			}
			canvasOps = append(canvasOps, map[string]any{
				"type":   "patch_node",
				"id":     it.NodeID,
				"before": before,
				"patch":  patch,
			})
		}

		it.Prompt = nextPrompt
		it.SpecHash = ComputeSpecHash(it.NodeID, batch.Mode, nextPrompt, it.DurationSeconds, CleanMediaOptions(it.Options), it.SourceNodeIDs)
		it.Status = agentdto.MediaBatchItemPending
		it.TaskID = ""
		it.ClientTaskID = ""
		it.NextRetryAt = nil
		it.Error = ""
		it.RetryCount++
		it.UpdatedAt = now
		changed = append(changed, *it)
	}

	if len(canvasOps) > 0 {
		if _, err := s.canvas.ApplyOperations(ctx, batch.UserID, batch.ProjectID, "mb-retry-"+uuid.NewString(), project.Revision, canvasOps); err != nil {
			return nil, err
		}
	}

	encoded, err := EncodeItems(items)
	if err != nil {
		return nil, err
	}
	return &PreparedControl{
		Action:       "retry",
		Batch:        batch,
		Items:        items,
		Changed:      changed,
		NextPhase:    agentdto.MediaBatchPhaseRunning,
		CreatedNodes: createdNodes,
		ShouldStart:  true,
		Message:      fmt.Sprintf("已将 %d 个条目加入重试队列", len(targetIndexes)),
		Updates: map[string]any{
			"phase":      agentdto.MediaBatchPhaseRunning,
			"items_json": encoded,
			"updated_at": now,
		},
	}, nil
}

func locateBatchItem(items []BatchItem, req ControlItemInput) (int, error) {
	if req.Index != nil {
		idx := *req.Index
		if idx < 0 || idx >= len(items) {
			return -1, kernel.BadRequest(fmt.Sprintf("条目 index 越界：%d", idx))
		}
		return idx, nil
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		return -1, kernel.BadRequest("retry 条目必须提供 index 或 nodeId")
	}
	for i := range items {
		if items[i].NodeID == nodeID {
			return i, nil
		}
	}
	return -1, kernel.BadRequest("批次中不存在节点：" + nodeID)
}

func nodeHasFinishedArtifact(node map[string]any) bool {
	if node == nil {
		return false
	}
	if nodeMetaString(node, "storageKey", "assetId") != "" {
		return true
	}
	if nonDataMediaURL(nodeMetaString(node, "content")) != "" {
		return true
	}
	status := strings.ToLower(nodeMetaString(node, "status"))
	return status == "succeeded" || status == "success" || status == "completed"
}

func toLayoutNode(node map[string]any) agentservice.LayoutNode {
	nodeType := stringVal(node["type"])
	def := agentservice.NodeSize(nodeType)
	w := floatVal(node["width"])
	if w <= 0 {
		w = def.Width
	}
	h := floatVal(node["height"])
	if h <= 0 {
		h = def.Height
	}
	x, y := nodePos(node)
	return agentservice.LayoutNode{
		ID:      stringVal(node["id"]),
		Type:    nodeType,
		X:       x,
		Y:       y,
		Width:   w,
		Height:  h,
		Locked:  nodeMetaBool(node, "locked"),
		GroupID: nodeMetaString(node, "groupId"),
	}
}

func floatVal(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	default:
		return 0
	}
}

func buildControlResult(batch *agentmodel.MediaBatch, items []BatchItem, createdNodes []string, message string) *ControlResult {
	res := &ControlResult{
		BatchID:      batch.ID,
		Mode:         batch.Mode,
		Phase:        batch.Phase,
		Concurrency:  batch.Concurrency,
		Total:        len(items),
		Items:        make([]agentdto.MediaBatchItemProgress, 0, len(items)),
		CreatedNodes: createdNodes,
		Message:      message,
	}
	for _, it := range items {
		switch it.Status {
		case agentdto.MediaBatchItemPending:
			res.Pending++
		case agentdto.MediaBatchItemSubmitting, agentdto.MediaBatchItemSubmitted:
			res.Submitted++
		case agentdto.MediaBatchItemSucceeded:
			res.Succeeded++
		case agentdto.MediaBatchItemFailed:
			res.Failed++
		case agentdto.MediaBatchItemCancelled:
			res.Cancelled++
		}
		res.Items = append(res.Items, agentdto.MediaBatchItemProgress{
			Index:    it.Index,
			NodeID:   it.NodeID,
			Title:    it.Title,
			Status:   ExternalItemStatus(it.Status),
			Error:    it.Error,
			Attempts: it.Attempts,
		})
	}
	return res
}
