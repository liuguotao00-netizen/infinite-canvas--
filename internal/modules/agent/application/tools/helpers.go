package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
)

// ToolSideEffects 描述单次画布工具预览/执行产生的强类型副作用，彻底替代 map 魔法键传递。
type ToolSideEffects struct {
	AnchorCardSync       *agentdto.FrozenAnchorCardSync
	RenameConversationTo string
}

// ExecContext 是单次工具调用的只读/写上下文，由 application 提供。
type ExecContext struct {
	PreparePayment func(agentdto.MediaTaskRequest) error
	Preview        func(int64, []map[string]any, map[string]any, ToolSideEffects) error
	PreviewBridge  func(BridgeFrozenCommand) error
	// ReadSnapshot 只供纯画布查询，写操作每次都重读实际版本。
	ReadSnapshot          *agentdto.CanvasProjectSnapshot
	Ctx                   context.Context
	UserID                string
	RunID                 string
	ConversationID        string
	ProjectID             string
	CallID                string
	PermissionMode        string
	Selection             agentdto.ModelSelection
	AgentState            map[string]any
	AgentTurnID           string
	MaxCredits            float64
	MaxSteps              int
	MaxGenerationTasks    int
	MaxVideoSeconds       int
	SelectedNodeIDs       []string
	SkillPool             []agentdto.SkillCatalogEntry
	KnowledgeAutoSystem   bool
	KnowledgePresets      []string
	KnowledgePinnedIDs    []string
	KnowledgeMentionedIDs []string
	MemoryMode            string
	ProfileJSON           string
	MediaBudget           *agentservice.MediaBudget
	Model                 agentdto.ResolvedModelInfo
	PendingImageCount     int
	ImageInspectCalls     int
	ImageInspectCounts    map[string]int
	// DisabledTools 记录当前管理员禁用的工具集合，供 apply_canvas_batch 预扫防绕过。
	DisabledTools map[string]bool
	// ReadOnlyReuseOnly 为 true 时，媒体工具仅允许命中已有 loading/success 节点复用，未命中则直接返回冲突不落盘。
	ReadOnlyReuseOnly      bool
	OnStageInspectedImages func([]agentdto.StagedImageInspection)
	OnStateChange          func(map[string]any) error
	OnTaskCreated          func(taskID string)
	OnCanvasChanged        func(revision int64, baseRevision int64, mutationID string, nodeIDs []string, operations []map[string]any)

	// mutationSeq 为同一工具调用内的多次画布写入提供递增序号，避免复用幂等键导致后续写入被回执去重。
	mutationSeq atomic.Int64
	// batch 仅在批量画布工具内部使用：把多个子操作合并为一个原子操作组再统一进入审批。
	batch *canvasBatch
}

type executeDeps struct {
	canvas      agentdto.CanvasPort
	catalog     agentdto.CatalogPort
	skills      agentdto.SkillPort
	knowledge   agentdto.KnowledgePort
	anchorCards agentdto.AnchorCardPort
	localBridge agentdto.LocalBridgePort
	media       agentdto.MediaTaskPort
	assets      agentdto.MediaAssetPort
	memory      agentdto.MemoryToolPort
	video       VideoAnalyzer
	prepare     ImagePreparer
}

func errorResult(code, message string) map[string]any {
	return map[string]any{
		"ok":             false,
		"code":           code,
		"message":        message,
		"errorClass":     "invalid_arguments",
		"retryable":      false,
		"requiredAction": "fix_arguments",
	}
}

func stateConflictResult(message string, revision int64) map[string]any {
	return map[string]any{
		"ok":             false,
		"code":           "state_conflict",
		"message":        message,
		"errorClass":     "state_conflict",
		"retryable":      true,
		"requiredAction": "reread_canvas",
		"revision":       revision,
	}
}

// classifyCanvasProjectError 将画布读取失败按上下文取消/超时、5xx 上游故障、403 无权访问与 404 不存在精确分类，
// 避免把网络超时或服务端 5xx 误报为 canvas_not_found。
func classifyCanvasProjectError(ctx context.Context, err error) map[string]any {
	if (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) || errors.Is(err, context.DeadlineExceeded) {
		return map[string]any{
			"ok": false, "code": "timeout", "message": "读取画布超时，请稍后重试",
			"errorClass": "timeout", "retryable": true, "requiredAction": "retry",
		}
	}
	if (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) || errors.Is(err, context.Canceled) {
		return map[string]any{
			"ok": false, "code": "cancelled", "message": "读取画布已取消",
			"errorClass": "cancelled", "retryable": false, "requiredAction": "report_to_user",
		}
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		msg := kernel.FirstNonEmpty(strings.TrimSpace(appErr.Message), strings.TrimSpace(appErr.Error()), "读取画布失败")
		switch {
		case appErr.Status >= 500:
			return map[string]any{
				"ok": false, "code": "canvas_unavailable", "message": msg,
				"errorClass": "upstream_failure", "retryable": true, "requiredAction": "retry",
			}
		case appErr.Status == 403 || appErr.Status == 401:
			return map[string]any{
				"ok": false, "code": "canvas_forbidden", "message": msg,
				"errorClass": "permission_violation", "retryable": false, "requiredAction": "report_to_user",
			}
		case appErr.Status == 404:
			return map[string]any{
				"ok": false, "code": "canvas_not_found", "message": msg,
				"errorClass": "state_conflict", "retryable": false, "requiredAction": "report_to_user",
			}
		}
	}
	msg := "画布不存在或无权访问"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		msg = err.Error()
	}
	return map[string]any{
		"ok": false, "code": "canvas_not_found", "message": msg,
		"errorClass": "state_conflict", "retryable": false, "requiredAction": "report_to_user",
	}
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return strings.TrimSpace(value)
}

func stringListArg(args map[string]any, key string) []string {
	raw, ok := args[key].([]any)
	if !ok {
		if direct, ok := args[key].([]string); ok {
			return uniqueStrings(direct)
		}
		return nil
	}
	values := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			values = append(values, strings.TrimSpace(text))
		}
	}
	return uniqueStrings(values)
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func boolArg(args map[string]any, key string) (bool, bool) {
	value, ok := args[key].(bool)
	return value, ok
}

func numberArg(args map[string]any, key string) (float64, bool) {
	value, ok := directFloat(args[key])
	return value, ok
}

func directFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func intArg(args map[string]any, key string) (int, bool) {
	value, ok := numberArg(args, key)
	if !ok {
		return 0, false
	}
	return int(math.Round(value)), true
}

func newID(prefix string) string {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixNano(), hex.EncodeToString(random))
}

func mapField(object map[string]any, key string) map[string]any {
	if object == nil {
		return nil
	}
	value, _ := object[key].(map[string]any)
	return value
}

func metadataOf(node map[string]any) map[string]any {
	return mapField(node, "metadata")
}

func nodeIDOf(node map[string]any) string {
	value, _ := node["id"].(string)
	return value
}

func nodeTypeOf(node map[string]any) string {
	value, _ := node["type"].(string)
	return value
}

func nodeTitleOf(node map[string]any) string {
	value, _ := node["title"].(string)
	return value
}

func nodeNumber(node map[string]any, key string) float64 {
	value, _ := directFloat(node[key])
	return value
}

func nodePosition(node map[string]any) (float64, float64) {
	position := mapField(node, "position")
	x, _ := directFloat(position["x"])
	y, _ := directFloat(position["y"])
	return x, y
}

func nodePrompt(node map[string]any) string {
	metadata := metadataOf(node)
	if value, _ := metadata["prompt"].(string); strings.TrimSpace(value) != "" {
		return value
	}
	if value, _ := metadata["composerContent"].(string); strings.TrimSpace(value) != "" {
		return value
	}
	if nodeTypeOf(node) == "text" {
		value, _ := metadata["content"].(string)
		return value
	}
	return ""
}

func nodeSummary(node map[string]any) map[string]any {
	metadata := metadataOf(node)
	content, _ := metadata["content"].(string)
	nodeType := nodeTypeOf(node)
	summary := map[string]any{
		"id":     nodeIDOf(node),
		"type":   nodeType,
		"title":  nodeTitleOf(node),
		"status": kernel.FirstNonBlankRaw(stringValue(metadata["status"]), "idle"),
		"prompt": agentservice.TruncateUTF8(nodePrompt(node), 4000),
	}
	switch nodeType {
	case "text":
		summary["text"] = kernel.TruncateRunes(content, 4000)
	case "character", "product":
		// 角色卡/商品卡的 metadata.content 存文本摘要，绝不可误判为 mediaUrl；真实媒体状态按激活参考图计算。
		activeImgs := anchorcard.ActiveImages(node)
		summary["hasMedia"] = len(activeImgs) > 0
		summary["activeImageCount"] = len(activeImgs)
		if sourceCardID := stringValue(metadata["sourceCardId"]); sourceCardID != "" {
			summary["sourceCardId"] = sourceCardID
		}
		if content != "" {
			summary["summary"] = kernel.TruncateRunes(content, 400)
		}
	default:
		summary["hasMedia"] = content != ""
		if content != "" && !strings.HasPrefix(content, "data:") {
			summary["mediaUrl"] = content
		}
	}
	for _, key := range []string{"model", "size", "seconds", "generateAudio", "progress", "errorDetails", "groupId", "assetId"} {
		if value, exists := metadata[key]; exists && value != nil {
			outKey := key
			switch key {
			case "errorDetails":
				outKey = "error"
			}
			summary[outKey] = value
		}
	}
	if taskID := taskIDFromNode(node); taskID != "" {
		summary["taskId"] = taskID
	}
	return summary
}

// nodeDetailSummary 用于 get_node / get_selected_nodes / 建卡工具回执，在 nodeSummary 基础上展开角色卡与商品卡完整定义。
func nodeDetailSummary(node map[string]any) map[string]any {
	summary := nodeSummary(node)
	metadata := metadataOf(node)
	nodeType := nodeTypeOf(node)
	if nodeType == "character" {
		if card, ok := anchorcard.CharacterFromNode(node); ok {
			summary["characterCard"] = anchorcard.CharacterToMap(card)
			_, hasVoice := anchorcard.VoiceSampleFromNode(node)
			summary["hasVoiceSample"] = hasVoice
		}
		if rev, ok := metadataIntValue(metadata, "sourceCardRevision"); ok {
			summary["sourceCardRevision"] = rev
		}
		if policy := stringValue(metadata["cardSyncPolicy"]); policy != "" {
			summary["cardSyncPolicy"] = policy
		}
	} else if nodeType == "product" {
		if card, ok := anchorcard.ProductFromNode(node); ok {
			summary["productCard"] = anchorcard.ProductToMap(card)
		}
		if rev, ok := metadataIntValue(metadata, "sourceCardRevision"); ok {
			summary["sourceCardRevision"] = rev
		}
		if policy := stringValue(metadata["cardSyncPolicy"]); policy != "" {
			summary["cardSyncPolicy"] = policy
		}
	}
	return summary
}

func taskIDFromNode(node map[string]any) string {
	metadata := metadataOf(node)
	value, _ := metadata["taskId"].(string)
	return strings.TrimSpace(value)
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func layoutNodes(nodes []map[string]any) []agentservice.LayoutNode {
	result := make([]agentservice.LayoutNode, 0, len(nodes))
	for _, node := range nodes {
		x, y := nodePosition(node)
		width, height := nodeNumber(node, "width"), nodeNumber(node, "height")
		if width <= 0 || height <= 0 {
			size := agentservice.NodeSize(nodeTypeOf(node))
			if width <= 0 {
				width = size.Width
			}
			if height <= 0 {
				height = size.Height
			}
		}
		metadata := metadataOf(node)
		groupId, _ := metadata["groupId"].(string)
		isBatchRoot, _ := metadata["isBatchRoot"].(bool)
		locked, _ := metadata["locked"].(bool)
		result = append(result, agentservice.LayoutNode{
			ID: nodeIDOf(node), Type: nodeTypeOf(node), X: x, Y: y, Width: width, Height: height,
			Locked: locked, GroupID: groupId, BatchRoot: isBatchRoot,
		})
	}
	return result
}

func findNode(nodes []map[string]any, id string) map[string]any {
	for _, node := range nodes {
		if nodeIDOf(node) == id {
			return node
		}
	}
	return nil
}

func findConnection(connections []map[string]any, id string) map[string]any {
	for _, conn := range connections {
		if value, _ := conn["id"].(string); value == id {
			return conn
		}
	}
	return nil
}

func jsonCloneMap(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return map[string]any{}
	}
	return out
}
