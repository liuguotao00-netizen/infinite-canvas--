package mediabatch

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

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

// extractNodePrompt 仅从规范节点 metadata 字段读取提示词（硬切移除旧非规范 description 兜底）。
func extractNodePrompt(node map[string]any) string {
	return nodeMetaString(node, "prompt", "composerContent", "content", "text")
}

func extractIncomingReferences(
	nodeID, mode string,
	nodeByID map[string]map[string]any,
	connections []map[string]any,
) ([]string, agentservice.ExpandedMediaSources) {
	sourceIDs := make([]string, 0)
	roles := make(map[string]string)
	for _, conn := range connections {
		if stringVal(conn["toNodeId"]) != nodeID {
			continue
		}
		fromID := stringVal(conn["fromNodeId"])
		if fromID == "" {
			continue
		}
		if _, exists := nodeByID[fromID]; !exists {
			continue
		}
		sourceIDs = append(sourceIDs, fromID)
		if role := stringVal(conn["role"]); role != "" {
			roles[fromID] = role
		}
	}
	sourceIDs = uniqueTrimmedStrings(sourceIDs)
	expanded, _ := agentservice.ExpandMediaSourcesFromMap(nodeByID, sourceIDs, mode, roles)
	return sourceIDs, expanded
}

func extractExplicitSourceReferences(
	sourceIDs []string,
	mode string,
	nodeByID map[string]map[string]any,
	capReg *canvascap.Registry,
) ([]string, agentservice.ExpandedMediaSources, error) {
	targetStub := map[string]any{"type": mode}
	for _, srcID := range sourceIDs {
		src, ok := nodeByID[srcID]
		if !ok || src == nil {
			return nil, agentservice.ExpandedMediaSources{}, kernel.BadRequest("来源节点不存在：" + srcID)
		}
		if err := capReg.ValidateConnection(src, targetStub); err != nil {
			return nil, agentservice.ExpandedMediaSources{}, kernel.BadRequest(fmt.Sprintf("来源节点 %s 不能连接到 %s 节点：%v", srcID, mode, err))
		}
	}
	expanded, missing := agentservice.ExpandMediaSourcesFromMap(nodeByID, sourceIDs, mode, nil)
	if missing != "" {
		return nil, agentservice.ExpandedMediaSources{}, kernel.BadRequest("来源节点不存在：" + missing)
	}
	return sourceIDs, expanded, nil
}

func uniqueTrimmedStrings(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func allocateBatchPlaceholderNodeID(mode, batchID, runID, callID string, idx int, nodeByID map[string]map[string]any, seen map[string]struct{}) string {
	for salt := 0; salt < 16; salt++ {
		seed := fmt.Sprintf("%s:%s:%s:%d:%d", batchID, runID, callID, idx, salt)
		candidate := fmt.Sprintf("%s-batch-%s", mode, sha256Hex(seed)[:12])
		if _, existsInCanvas := nodeByID[candidate]; existsInCanvas {
			continue
		}
		if _, existsInBatch := seen[candidate]; existsInBatch {
			continue
		}
		return candidate
	}
	return fmt.Sprintf("%s-batch-%s", mode, uuid.NewString()[:12])
}

func defaultBatchItemTitle(mode string, idx int, prompt string) string {
	prefix := map[string]string{
		"image": "图片",
		"video": "视频",
		"audio": "音频",
	}[mode]
	if prefix == "" {
		prefix = "媒体"
	}
	snippet := kernel.TruncateRunes(strings.TrimSpace(prompt), 18)
	if snippet == "" {
		return fmt.Sprintf("%s %02d", prefix, idx+1)
	}
	return fmt.Sprintf("%s %02d｜%s", prefix, idx+1, snippet)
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
	specKeys := []string{
		"size", "aspectRatio", "quality", "imageResolution", "transparentBackground",
		"vquality", "seconds", "generateAudio", "promptExtend", "outputFormat", "cameraFixed", "returnLastFrame",
		"audioFormat", "audioSpeed", "voice", "instructions",
	}
	allowedSpec := make(map[string]bool, len(specKeys))
	for _, k := range specKeys {
		allowedSpec[k] = true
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
