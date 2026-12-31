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
	"mfncanvas/internal/shared/canvascap"
)

// Prepare 校验批量媒体生成参数、核对占位节点状态并逐条无扣费 QuoteMedia，
// 报价与建单共用唯一锚点卡展开器 agentservice.ExpandMediaSourcesFromMap 与锁定词拼接，
// 汇总封顶金额 capMicrocredits = sum(reserved*(1+maxRetries)) 核对轮次预算后持久化为 phase="approval"。
func (s *Service) Prepare(ctx context.Context, input PrepareInput) (*PrepareResult, error) {
	if s.canvas == nil || s.media == nil || s.store == nil {
		return nil, kernel.NewAppError(503, "批量媒体服务尚未就绪")
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode != "image" && mode != "video" && mode != "audio" {
		return nil, kernel.BadRequest("mode 必须为 image、video 或 audio")
	}
	if len(input.Items) == 0 || len(input.Items) > MaxItems {
		return nil, kernel.BadRequest(fmt.Sprintf("items 数量必须在 1..%d 之间", MaxItems))
	}
	concurrency := input.Concurrency
	if concurrency == 0 {
		concurrency = DefaultConcurrency
	}
	if concurrency < MinConcurrency || concurrency > MaxConcurrency {
		return nil, kernel.BadRequest(fmt.Sprintf("concurrency 必须在 %d..%d 之间", MinConcurrency, MaxConcurrency))
	}
	maxRetries := DefaultMaxRetries
	if input.MaxRetriesPerItem != nil {
		maxRetries = *input.MaxRetriesPerItem
	}
	if maxRetries < 0 || maxRetries > MaxRetriesLimit {
		return nil, kernel.BadRequest(fmt.Sprintf("maxRetriesPerItem 必须在 0..%d 之间", MaxRetriesLimit))
	}

	project, err := s.canvas.GetProject(ctx, input.UserID, input.ProjectID)
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[string]map[string]any, len(project.Nodes))
	for _, node := range project.Nodes {
		if id := stringVal(node["id"]); id != "" {
			nodeByID[id] = node
		}
	}

	seenNodes := make(map[string]struct{}, len(input.Items))
	items := make([]BatchItem, 0, len(input.Items))
	var baseTotal int64
	var capTotal int64
	var totalVideoSecs int
	var modelName string
	now := time.Now().UTC()
	batchID := "mb-" + uuid.NewString()
	groupTitle := strings.TrimSpace(input.GroupTitle)
	capReg := canvascap.BuiltinRegistry()

	for idx, rawItem := range input.Items {
		nodeID := strings.TrimSpace(rawItem.NodeID)
		createNode := false
		var title, prompt string
		var sourceIDs []string
		var expanded agentservice.ExpandedMediaSources

		if nodeID != "" {
			if _, dup := seenNodes[nodeID]; dup {
				return nil, kernel.BadRequest("items 中存在重复的 nodeId：" + nodeID)
			}
			seenNodes[nodeID] = struct{}{}

			node, ok := nodeByID[nodeID]
			if !ok {
				return nil, kernel.BadRequest("占位节点不存在：" + nodeID)
			}
			if err := validatePlaceholderNode(node, mode); err != nil {
				return nil, err
			}
			prompt = strings.TrimSpace(rawItem.Prompt)
			if prompt == "" {
				prompt = extractNodePrompt(node)
			}
			if prompt == "" {
				return nil, kernel.BadRequest("占位节点缺少提示词：" + nodeID)
			}
			title = strings.TrimSpace(rawItem.Title)
			if title == "" {
				title = stringVal(node["title"])
			}
			explicitSources := uniqueTrimmedStrings(rawItem.SourceNodeIDs)
			if len(explicitSources) > 0 {
				var srcErr error
				sourceIDs, expanded, srcErr = extractExplicitSourceReferences(explicitSources, mode, nodeByID, capReg)
				if srcErr != nil {
					return nil, srcErr
				}
			} else {
				sourceIDs, expanded = extractIncomingReferences(nodeID, mode, nodeByID, project.Connections)
			}
		} else {
			// 新建条目：预览/准备阶段仅预分配确定性 nodeId 并校验来源与预检报价，绝不向画布写入未批准的脏节点。
			prompt = strings.TrimSpace(rawItem.Prompt)
			if prompt == "" {
				return nil, kernel.BadRequest(fmt.Sprintf("第 %d 项省略 nodeId 新建节点时必须提供非空 prompt", idx+1))
			}
			createNode = true
			nodeID = allocateBatchPlaceholderNodeID(mode, batchID, input.RunID, input.CallID, idx, nodeByID, seenNodes)
			seenNodes[nodeID] = struct{}{}
			title = strings.TrimSpace(rawItem.Title)
			if title == "" {
				title = defaultBatchItemTitle(mode, idx, prompt)
			}
			explicitSources := uniqueTrimmedStrings(rawItem.SourceNodeIDs)
			if len(explicitSources) > 0 {
				var srcErr error
				sourceIDs, expanded, srcErr = extractExplicitSourceReferences(explicitSources, mode, nodeByID, capReg)
				if srcErr != nil {
					return nil, srcErr
				}
			} else {
				sourceIDs = []string{}
			}
		}

		opts := CleanMediaOptions(input.Options)
		if itemSize := strings.TrimSpace(rawItem.Size); itemSize != "" {
			opts["size"] = itemSize
		}
		durSecs := rawItem.DurationSeconds
		if mode == "video" {
			if durSecs <= 0 {
				durSecs = intVal(opts["seconds"])
			}
			if durSecs > 0 {
				opts["seconds"] = durSecs
				totalVideoSecs += durSecs
			}
			if rawItem.PromptExtend != nil {
				opts["promptExtend"] = *rawItem.PromptExtend
			}
			if outFmt := strings.ToLower(strings.TrimSpace(rawItem.OutputFormat)); outFmt == "mp4" || outFmt == "mov" {
				opts["outputFormat"] = outFmt
			}
			if rawItem.CameraFixed != nil {
				opts["cameraFixed"] = *rawItem.CameraFixed
			}
			if rawItem.ReturnLastFrame != nil {
				opts["returnLastFrame"] = *rawItem.ReturnLastFrame
			}
		}

		quotePrompt := agentservice.ComposePromptWithAnchorBlock(prompt, expanded.AnchorPromptBlock)
		quoteKey := fmt.Sprintf("batch:%s:quote:%d", batchID, idx)
		req := agentdto.MediaTaskRequest{
			UserID:          input.UserID,
			RunID:           input.RunID,
			ProjectID:       input.ProjectID,
			NodeID:          nodeID,
			TaskType:        "canvas_" + mode,
			Mode:            mode,
			Prompt:          quotePrompt,
			Selection:       input.Selection,
			Options:         opts,
			ReferenceImages: expanded.ImageRefs,
			ReferenceVideos: expanded.VideoRefs,
			ReferenceAudios: expanded.AudioRefs,
			IdempotencyKey:  quoteKey,
			ClientTaskID:    quoteKey,
			SourceID:        input.ProjectID,
			AgentTurnID:     input.AgentTurnID,
			VideoSeconds:    durSecs,
		}
		price, quoteErr := s.media.QuoteMedia(ctx, req)
		if quoteErr != nil {
			return nil, quoteErr
		}
		price = price.Normalize()
		if strings.TrimSpace(price.Model) == "" {
			return nil, kernel.BadRequest("节点报价不可用：" + nodeID)
		}
		if !price.IsFree() && (price.Amount <= 0 || price.ReservedAmount <= 0 || price.ChargeLimit <= 0) {
			return nil, kernel.BadRequest("节点报价不可用：" + nodeID)
		}
		if modelName == "" {
			modelName = price.Model
		}
		quotedAmount := price.Amount
		reservedAmount := price.ReservedAmount
		chargeLimit := price.ChargeLimit
		if price.IsFree() {
			quotedAmount = 0
			reservedAmount = 0
			chargeLimit = 0
		}
		baseTotal += quotedAmount
		capTotal += reservedAmount * int64(1+maxRetries)

		itemGroupTitle := ""
		if idx == 0 {
			itemGroupTitle = groupTitle
		}
		items = append(items, BatchItem{
			Index:                      idx,
			NodeID:                     nodeID,
			CreateNode:                 createNode,
			GroupTitle:                 itemGroupTitle,
			Title:                      title,
			Prompt:                     prompt,
			DurationSeconds:            durSecs,
			SourceNodeIDs:              sourceIDs,
			ReferenceImages:            expanded.ImageRefs,
			ReferenceVideos:            expanded.VideoRefs,
			ReferenceAudios:            expanded.AudioRefs,
			Selection:                  input.Selection,
			Options:                    opts,
			ResolvedHash:               ComputeResolvedHash(price),
			SpecHash:                   ComputeSpecHash(nodeID, mode, prompt, durSecs, opts, sourceIDs),
			AmountMicrocredits:         quotedAmount,
			QuotedAmountMicrocredits:   quotedAmount,
			ReservedAmountMicrocredits: reservedAmount,
			ChargeLimitMicrocredits:    chargeLimit,
			Price:                      price,
			Status:                     agentdto.MediaBatchItemPending,
			UpdatedAt:                  now,
		})
	}

	if err := checkBatchTurnBudget(input.MaxCreditsMicrocredits, input.UsedCreditsMicrocredits, capTotal,
		input.MaxGenerationTasks, input.UsedGenerationTasks, len(items)*(1+maxRetries),
		input.MaxVideoSeconds, input.UsedVideoSeconds, totalVideoSecs*(1+maxRetries)); err != nil {
		return nil, err
	}

	itemsJSON, err := EncodeItems(items)
	if err != nil {
		return nil, err
	}
	batch := &agentmodel.MediaBatch{
		ID:              batchID,
		UserID:          strings.TrimSpace(input.UserID),
		ProjectID:       strings.TrimSpace(input.ProjectID),
		ConversationID:  strings.TrimSpace(input.ConversationID),
		RunID:           strings.TrimSpace(input.RunID),
		CallID:          strings.TrimSpace(input.CallID),
		ApprovalID:      strings.TrimSpace(input.ApprovalID),
		Mode:            mode,
		ModelName:       modelName,
		Phase:           agentdto.MediaBatchPhaseApproval,
		Concurrency:     concurrency,
		Canary:          input.Canary,
		MaxRetries:      maxRetries,
		CapMicrocredits: capTotal,
		TotalItems:      len(items),
		ItemsJSON:       itemsJSON,
		Revision:        1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.store.CreateMediaBatchTx(ctx, batch); err != nil {
		return nil, err
	}
	return &PrepareResult{
		Batch:            batch,
		Items:            items,
		CapMicrocredits:  capTotal,
		BaseMicrocredits: baseTotal,
		TotalVideoSecs:   totalVideoSecs,
	}, nil
}

// ReviseBatch 批量修改待审批批次的模型或规格参数，逐条无扣费重新报价并更新单价、哈希、视频秒数预算与总封顶。
func (s *Service) ReviseBatch(ctx context.Context, input ReviseBatchInput) (*agentmodel.MediaBatch, []BatchItem, error) {
	if s.store == nil || s.media == nil {
		return nil, nil, kernel.NewAppError(503, "批量媒体服务尚未就绪")
	}
	var batch *agentmodel.MediaBatch
	var found bool
	var err error
	if strings.TrimSpace(input.BatchID) != "" {
		batch, found, err = s.store.GetMediaBatch(ctx, input.BatchID)
	} else if strings.TrimSpace(input.ApprovalID) != "" {
		batch, found, err = s.store.GetMediaBatchByApproval(ctx, input.ApprovalID)
	}
	if err != nil {
		return nil, nil, err
	}
	if !found || batch == nil {
		return nil, nil, kernel.NotFound("批量媒体记录不存在")
	}
	if batch.Phase != agentdto.MediaBatchPhaseApproval {
		return nil, nil, kernel.BadRequest("只有待审批状态的批次支持改模或改规格")
	}
	items, err := DecodeItems(batch.ItemsJSON)
	if err != nil {
		return nil, nil, err
	}
	// 若画布可用，读取一次最新节点以补全锚点卡锁定提示词，保持与 Prepare/提交口径一致。
	var nodeByID map[string]map[string]any
	if s.canvas != nil {
		if project, getErr := s.canvas.GetProject(ctx, batch.UserID, batch.ProjectID); getErr == nil {
			nodeByID = make(map[string]map[string]any, len(project.Nodes))
			for _, n := range project.Nodes {
				if id := stringVal(n["id"]); id != "" {
					nodeByID[id] = n
				}
			}
		}
	}
	var capTotal int64
	var totalVideoSecs int
	var modelName string
	now := time.Now().UTC()

	for i := range items {
		it := &items[i]
		oldModelKey := batchModelIdentity(it.Selection)
		if input.Selection != nil {
			it.Selection = *input.Selection
		}
		if patchErr := applyBatchPatchToItem(it, input.Patch, oldModelKey); patchErr != nil {
			return nil, nil, patchErr
		}
		if batch.Mode == "video" && it.DurationSeconds > 0 {
			totalVideoSecs += it.DurationSeconds
		}

		quotePrompt := it.Prompt
		if len(nodeByID) > 0 && len(it.SourceNodeIDs) > 0 {
			if expanded, missing := agentservice.ExpandMediaSourcesFromMap(nodeByID, it.SourceNodeIDs, batch.Mode, nil); missing == "" {
				quotePrompt = agentservice.ComposePromptWithAnchorBlock(it.Prompt, expanded.AnchorPromptBlock)
			}
		}
		reviseKey := fmt.Sprintf("batch:%s:revise:%d:%d", batch.ID, batch.Revision+1, i)
		req := agentdto.MediaTaskRequest{
			UserID:          batch.UserID,
			RunID:           batch.RunID,
			ProjectID:       batch.ProjectID,
			NodeID:          it.NodeID,
			TaskType:        "canvas_" + batch.Mode,
			Mode:            batch.Mode,
			Prompt:          quotePrompt,
			Selection:       it.Selection,
			Options:         it.Options,
			ReferenceImages: it.ReferenceImages,
			ReferenceVideos: it.ReferenceVideos,
			ReferenceAudios: it.ReferenceAudios,
			IdempotencyKey:  reviseKey,
			ClientTaskID:    reviseKey,
			SourceID:        batch.ProjectID,
			VideoSeconds:    it.DurationSeconds,
		}
		price, quoteErr := s.media.QuoteMedia(ctx, req)
		if quoteErr != nil {
			return nil, nil, quoteErr
		}
		price = price.Normalize()
		if strings.TrimSpace(price.Model) == "" {
			return nil, nil, kernel.BadRequest("重报价不可用：" + it.NodeID)
		}
		if !price.IsFree() && (price.Amount <= 0 || price.ReservedAmount <= 0 || price.ChargeLimit <= 0) {
			return nil, nil, kernel.BadRequest("重报价不可用：" + it.NodeID)
		}
		if modelName == "" {
			modelName = price.Model
		}
		quotedAmount := price.Amount
		reservedAmount := price.ReservedAmount
		chargeLimit := price.ChargeLimit
		if price.IsFree() {
			quotedAmount = 0
			reservedAmount = 0
			chargeLimit = 0
		}
		it.AmountMicrocredits = quotedAmount
		it.QuotedAmountMicrocredits = quotedAmount
		it.ReservedAmountMicrocredits = reservedAmount
		it.ChargeLimitMicrocredits = chargeLimit
		it.Price = price
		it.ResolvedHash = ComputeResolvedHash(price)
		it.SpecHash = ComputeSpecHash(it.NodeID, batch.Mode, it.Prompt, it.DurationSeconds, CleanMediaOptions(it.Options), it.SourceNodeIDs)
		it.UpdatedAt = now
		capTotal += reservedAmount * int64(1+batch.MaxRetries)
	}

	multiplier := 1 + batch.MaxRetries
	if err := checkBatchTurnBudget(
		input.MaxCreditsMicrocredits, input.UsedCreditsMicrocredits, capTotal,
		input.MaxGenerationTasks, input.UsedGenerationTasks, len(items)*multiplier,
		input.MaxVideoSeconds, input.UsedVideoSeconds, totalVideoSecs*multiplier,
	); err != nil {
		return nil, nil, err
	}
	encoded, err := EncodeItems(items)
	if err != nil {
		return nil, nil, err
	}
	casUpdates := map[string]any{
		"model_name":       modelName,
		"cap_microcredits": capTotal,
		"items_json":       encoded,
		"updated_at":       now,
	}
	nextApprovalID := strings.TrimSpace(input.NextApprovalID)
	if nextApprovalID != "" {
		casUpdates["approval_id"] = nextApprovalID
	}
	ok, err := s.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, casUpdates)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, kernel.Conflict("批量媒体状态已变化，请刷新重试")
	}
	batch.ModelName = modelName
	batch.CapMicrocredits = capTotal
	batch.ItemsJSON = encoded
	if nextApprovalID != "" {
		batch.ApprovalID = nextApprovalID
	}
	batch.Revision++
	batch.UpdatedAt = now
	return batch, items, nil
}
