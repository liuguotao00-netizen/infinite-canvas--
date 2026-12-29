package mediabatch

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/kernel"
)

// Prepare 校验批量媒体生成参数、核对占位节点状态并逐条无扣费 QuoteMedia，
// 汇总封顶金额 capMicrocredits = sum(amount*(1+maxRetries)) 核对轮次预算后持久化为 phase="approval"。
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

	for idx, rawItem := range input.Items {
		nodeID := strings.TrimSpace(rawItem.NodeID)
		if nodeID == "" {
			return nil, kernel.BadRequest(fmt.Sprintf("第 %d 项缺少 nodeId", idx+1))
		}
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

		prompt := strings.TrimSpace(rawItem.Prompt)
		if prompt == "" {
			prompt = extractNodePrompt(node)
		}
		if prompt == "" {
			return nil, kernel.BadRequest("占位节点缺少提示词：" + nodeID)
		}

		sourceIDs, refImgs, refVids, refAuds := extractIncomingReferences(nodeID, nodeByID, project.Connections)
		opts := CleanMediaOptions(input.Options)
		durSecs := rawItem.DurationSeconds
		if mode == "video" {
			if durSecs <= 0 {
				durSecs = intVal(opts["seconds"])
			}
			if durSecs > 0 {
				opts["seconds"] = durSecs
				totalVideoSecs += durSecs
			}
		}

		req := agentdto.MediaTaskRequest{
			UserID:          input.UserID,
			RunID:           input.RunID,
			ProjectID:       input.ProjectID,
			NodeID:          nodeID,
			TaskType:        mode,
			Mode:            mode,
			Prompt:          prompt,
			Selection:       input.Selection,
			Options:         opts,
			ReferenceImages: refImgs,
			ReferenceVideos: refVids,
			ReferenceAudios: refAuds,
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

		items = append(items, BatchItem{
			Index:                      idx,
			NodeID:                     nodeID,
			Title:                      stringVal(node["title"]),
			Prompt:                     prompt,
			DurationSeconds:            durSecs,
			SourceNodeIDs:              sourceIDs,
			ReferenceImages:            refImgs,
			ReferenceVideos:            refVids,
			ReferenceAudios:            refAuds,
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
		ID:              "mb-" + uuid.NewString(),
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

// ReviseBatch 批量修改待审批批次的模型或规格参数，逐条无扣费重新报价并更新单价、哈希与总封顶。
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
	var capTotal int64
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

		req := agentdto.MediaTaskRequest{
			UserID:          batch.UserID,
			RunID:           batch.RunID,
			ProjectID:       batch.ProjectID,
			NodeID:          it.NodeID,
			TaskType:        batch.Mode,
			Mode:            batch.Mode,
			Prompt:          it.Prompt,
			Selection:       it.Selection,
			Options:         it.Options,
			ReferenceImages: it.ReferenceImages,
			ReferenceVideos: it.ReferenceVideos,
			ReferenceAudios: it.ReferenceAudios,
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

	if input.MaxCreditsMicrocredits > 0 && input.UsedCreditsMicrocredits+capTotal > input.MaxCreditsMicrocredits {
		return nil, nil, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "重报价后批量封顶超出本轮积分预算")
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

func validatePlaceholderNode(node map[string]any, mode string) error {
	nodeID := stringVal(node["id"])
	nodeType := strings.ToLower(stringVal(node["type"]))
	if nodeType != mode {
		return kernel.BadRequest(fmt.Sprintf("节点 %s 类型为 %s，与批次模式 %s 不匹配", nodeID, nodeType, mode))
	}
	if nodeMetaBool(node, "locked") {
		return kernel.BadRequest("占位节点已锁定，不能批量生成：" + nodeID)
	}
	status := strings.ToLower(nodeMetaString(node, "status"))
	if status == "loading" || status == "running" || status == "generating" || status == "pending" {
		return kernel.BadRequest("占位节点已有在途生成任务：" + nodeID)
	}
	if taskID := nodeMetaString(node, "taskId"); taskID != "" && (status == "loading" || status == "running") {
		return kernel.BadRequest("占位节点已有在途生成任务：" + nodeID)
	}
	return nil
}

func extractNodePrompt(node map[string]any) string {
	return nodeMetaString(node, "prompt", "composerContent", "content", "text", "description")
}

func extractIncomingReferences(nodeID string, nodeByID map[string]map[string]any, connections []map[string]any) ([]string, []agentdto.MediaRefInfo, []agentdto.MediaRefInfo, []agentdto.MediaRefInfo) {
	sourceIDs := make([]string, 0)
	var imgs, vids, auds []agentdto.MediaRefInfo
	for _, conn := range connections {
		if stringVal(conn["toNodeId"]) != nodeID {
			continue
		}
		fromID := stringVal(conn["fromNodeId"])
		if fromID == "" {
			continue
		}
		sourceIDs = append(sourceIDs, fromID)
		src, ok := nodeByID[fromID]
		if !ok {
			continue
		}
		ref := agentdto.MediaRefInfo{
			StorageKey: nodeMetaString(src, "storageKey"),
			URL:        nonDataMediaURL(nodeMetaString(src, "mediaUrl", "url", "src", "content")),
			MimeType:   nodeMetaString(src, "mimeType"),
			Role:       stringVal(conn["role"]),
		}
		if ref.StorageKey == "" && ref.URL == "" {
			continue
		}
		switch strings.ToLower(stringVal(src["type"])) {
		case "image":
			imgs = append(imgs, ref)
		case "video":
			vids = append(vids, ref)
		case "audio":
			auds = append(auds, ref)
		}
	}
	return sourceIDs, imgs, vids, auds
}

// ComputeResolvedHash 计算单条解析后模型/渠道/价档指纹，供提交前一致性复核。
func ComputeResolvedHash(price agentdto.MediaPrice) string {
	return sha256Hex(map[string]any{
		"model":                  price.Model,
		"channel":                price.Channel,
		"tier":                   price.Tier,
		"version":                price.Version,
		"pricePolicy":            price.PricePolicy,
		"logicalModelId":         price.LogicalModelID,
		"logicalModelRevisionId": price.LogicalModelRevisionID,
		"billingMode":            price.BillingMode,
	})
}

// ComputeSpecHash 计算单条生成规格与来源节点指纹，供提交前一致性复核。
// 对 nil 与空切片统一归一为 []string{}，避免 JSON omitempty 反序列化为 nil 导致哈希漂移。
func ComputeSpecHash(nodeID, mode, prompt string, durSecs int, opts map[string]any, sources []string) string {
	if sources == nil {
		sources = []string{}
	}
	return sha256Hex(map[string]any{
		"nodeId":          nodeID,
		"mode":            mode,
		"prompt":          prompt,
		"durationSeconds": durSecs,
		"options":         CleanMediaOptions(opts),
		"sourceNodeIds":   sources,
	})
}

func checkBatchTurnBudget(maxCredits, usedCredits, capMicro int64, maxTasks, usedTasks, batchMaxTasks, maxSecs, usedSecs, batchMaxSecs int) error {
	if maxCredits > 0 && capMicro > 0 && usedCredits+capMicro > maxCredits {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "批量媒体封顶金额超出本轮积分预算")
	}
	if maxTasks > 0 && usedTasks+batchMaxTasks > maxTasks {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "批量媒体任务数超出本轮生成任务上限")
	}
	if maxSecs > 0 && batchMaxSecs > 0 && usedSecs+batchMaxSecs > maxSecs {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "批量媒体视频总秒数超出本轮上限")
	}
	return nil
}

func batchModelIdentity(sel agentdto.ModelSelection) string {
	return strings.TrimSpace(sel.LogicalModelID) + "|" + strings.TrimSpace(sel.ChannelID) + "|" + strings.TrimSpace(sel.ModelKey)
}

func applyBatchPatchToItem(item *BatchItem, patch map[string]any, oldModelKey string) error {
	if item.Options == nil {
		item.Options = map[string]any{}
	}
	if logicalID := stringVal(patch["logicalModelId"]); logicalID != "" {
		item.Selection.LogicalModelID = logicalID
		item.Selection.ChannelID = ""
		item.Selection.ModelKey = ""
	} else if ch, mk := stringVal(patch["channelId"]), stringVal(patch["modelKey"]); ch != "" || mk != "" {
		item.Selection.LogicalModelID = ""
		item.Selection.ChannelID = ch
		item.Selection.ModelKey = mk
	}
	modelSwitched := batchModelIdentity(item.Selection) != oldModelKey
	specKeys := []string{"size", "aspectRatio", "quality", "vquality", "seconds", "generateAudio", "audioFormat", "audioSpeed", "voice", "instructions"}
	allowedSpec := map[string]bool{
		"size": true, "aspectRatio": true, "quality": true, "vquality": true,
		"seconds": true, "generateAudio": true, "audioFormat": true, "audioSpeed": true,
		"voice": true, "instructions": true,
	}
	if modelSwitched {
		for _, k := range specKeys {
			if _, explicitlySet := patch[k]; !explicitlySet {
				delete(item.Options, k)
				if k == "seconds" {
					item.DurationSeconds = 0
				}
			}
		}
	}
	// 显式支持 clearKeys（数组字符串）清空旧规格字段，恢复模型默认档位。
	for _, ck := range extractClearKeys(patch["clearKeys"]) {
		if !allowedSpec[ck] {
			continue
		}
		delete(item.Options, ck)
		if ck == "seconds" {
			item.DurationSeconds = 0
		}
	}
	for _, k := range specKeys {
		val, exists := patch[k]
		if !exists {
			continue
		}
		if val == nil || (stringVal(val) == "" && isString(val)) {
			delete(item.Options, k)
			if k == "seconds" {
				item.DurationSeconds = 0
			}
			continue
		}
		if k == "audioSpeed" {
			speed, ok := parseAudioSpeed(val)
			if !ok || math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0.25 || speed > 4 {
				return kernel.BadRequest("audioSpeed 必须是 0.25..4 之间的数值")
			}
			item.Options[k] = speed
			continue
		}
		item.Options[k] = val
		if k == "seconds" {
			item.DurationSeconds = intVal(val)
		}
	}
	return nil
}

func extractClearKeys(raw any) []string {
	switch typed := raw.(type) {
	case []string:
		out := make([]string, 0, len(typed))
		for _, s := range typed {
			if k := strings.TrimSpace(s); k != "" {
				out = append(out, k)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if k := stringVal(item); k != "" {
				out = append(out, k)
			}
		}
		return out
	default:
		return nil
	}
}

func parseAudioSpeed(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func isString(v any) bool {
	_, ok := v.(string)
	return ok
}
