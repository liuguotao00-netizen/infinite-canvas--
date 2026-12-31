package prompting

import (
	"encoding/json"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
)

const (
	// MaxCanvasContextNodes 限制写入系统提示词的画布节点数量上限。
	MaxCanvasContextNodes = 120
	// MaxCanvasContextConnections 限制写入系统提示词的连线数量上限。
	MaxCanvasContextConnections = 240
	// MaxCanvasContextTasks 限制写入系统提示词的任务摘要数量上限，避免大型画布导致上下文爆炸。
	MaxCanvasContextTasks = 120
	// MaxCanvasContextAnchorCards 限制顶层锚点卡索引条数上限。
	MaxCanvasContextAnchorCards = 40
)

// CanvasContextInput 是构造当前真实画布上下文 JSON 所需的全部纯数据输入。
type CanvasContextInput struct {
	Project          agentdto.CanvasProjectSnapshot
	AgentState       map[string]any
	SelectedNodeIDs  []string
	GenerationConfig map[string]any
}

// BuildCanvasContextJSON 生成受字节与条目上限保护的画布上下文 JSON：
// 1. 节点上限 120 条：优先保留选中、已批准/引用、上下游相连及 loading/error 状态节点；
// 2. 连线上限 240 条：仅保留两端节点均已入选的连线；
// 3. tasks 列表上限 120 条：优先保留 status 为 loading 或 error 的活跃/失败任务，再按原序补充其余任务。
func BuildCanvasContextJSON(input CanvasContextInput) string {
	project := input.Project
	selected := map[string]bool{}
	for _, id := range input.SelectedNodeIDs {
		selected[id] = true
	}
	prioritized := map[string]bool{}
	for id := range selected {
		prioritized[id] = true
	}
	for _, key := range []string{"approvedNodeIds", "referenceNodeIds"} {
		if list, ok := input.AgentState[key].([]any); ok {
			for _, item := range list {
				if id, ok := item.(string); ok {
					prioritized[id] = true
				}
			}
		}
	}
	for _, conn := range project.Connections {
		fromID := strVal(conn["fromNodeId"])
		toID := strVal(conn["toNodeId"])
		if prioritized[fromID] || prioritized[toID] {
			prioritized[fromID] = true
			prioritized[toID] = true
		}
	}
	for _, node := range project.Nodes {
		id := strVal(node["id"])
		nodeType := strVal(node["type"])
		meta := mapFieldAny(node, "metadata")
		status := strVal(meta["status"])
		if status == "loading" || status == "error" || nodeType == "character" || nodeType == "product" {
			prioritized[id] = true
		}
	}

	ordered := make([]map[string]any, 0, min(MaxCanvasContextNodes, len(project.Nodes)))
	included := map[string]bool{}
	appendNodes := func(requirePrioritized bool) {
		for _, node := range project.Nodes {
			if len(ordered) >= MaxCanvasContextNodes {
				return
			}
			id := strVal(node["id"])
			if requirePrioritized != prioritized[id] {
				continue
			}
			ordered = append(ordered, canvasContextNode(node))
			included[id] = true
		}
	}
	appendNodes(true)
	appendNodes(false)

	connections := make([]map[string]any, 0, min(MaxCanvasContextConnections, len(project.Connections)))
	for _, conn := range project.Connections {
		if len(connections) >= MaxCanvasContextConnections {
			break
		}
		fromID := strVal(conn["fromNodeId"])
		toID := strVal(conn["toNodeId"])
		if included[fromID] && included[toID] {
			connections = append(connections, map[string]any{
				"id": strVal(conn["id"]), "fromNodeId": fromID, "toNodeId": toID,
			})
		}
	}

	anchorIndex := make([]anchorcard.IndexEntry, 0, 8)
	for _, node := range project.Nodes {
		if len(anchorIndex) >= MaxCanvasContextAnchorCards {
			break
		}
		if entry, ok := anchorcard.BuildIndexEntry(node); ok {
			anchorIndex = append(anchorIndex, entry)
		}
	}

	tasks := selectCanvasContextTasks(project.Nodes, MaxCanvasContextTasks)
	generation := input.GenerationConfig
	if generation == nil {
		generation = map[string]any{}
	}
	selectedList := make([]string, 0, len(input.SelectedNodeIDs))
	selectedList = append(selectedList, input.SelectedNodeIDs...)
	payload := map[string]any{
		"project": map[string]any{
			"id": project.ID, "title": project.Title,
			"nodeCount": len(project.Nodes), "connectionCount": len(project.Connections),
		},
		"agentState":      input.AgentState,
		"selectedNodeIds": selectedList,
		"nodes":           ordered,
		"connections":     connections,
		"generation":      generation,
		"tasks":           tasks,
	}
	if len(anchorIndex) > 0 {
		payload["anchorCardIndex"] = anchorIndex
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return agentservice.TruncateUTF8(string(raw), agentservice.MaxPromptContextBytes)
}

// selectCanvasContextTasks 从画布节点中提取最多 limit 条任务摘要，优先保留 loading 与 error 状态任务。
func selectCanvasContextTasks(nodes []map[string]any, limit int) []map[string]any {
	if limit <= 0 {
		return []map[string]any{}
	}
	priority := make([]map[string]any, 0)
	others := make([]map[string]any, 0)
	for _, node := range nodes {
		meta := mapFieldAny(node, "metadata")
		taskID := strVal(meta["taskId"])
		if taskID == "" {
			continue
		}
		status := strVal(meta["status"])
		entry := map[string]any{
			"nodeId":   strVal(node["id"]),
			"type":     strVal(node["type"]),
			"status":   status,
			"taskId":   taskID,
			"progress": meta["progress"],
			"error":    strVal(meta["errorDetails"]),
		}
		if status == "loading" || status == "error" {
			priority = append(priority, entry)
		} else {
			others = append(others, entry)
		}
	}
	tasks := make([]map[string]any, 0, min(limit, len(priority)+len(others)))
	for _, item := range priority {
		if len(tasks) >= limit {
			return tasks
		}
		tasks = append(tasks, item)
	}
	for _, item := range others {
		if len(tasks) >= limit {
			return tasks
		}
		tasks = append(tasks, item)
	}
	return tasks
}

func canvasContextNode(node map[string]any) map[string]any {
	meta := mapFieldAny(node, "metadata")
	nodeType := strVal(node["type"])
	content := strVal(meta["content"])
	out := map[string]any{
		"id": strVal(node["id"]), "type": nodeType, "title": strVal(node["title"]),
	}
	switch nodeType {
	case "text":
		out["text"] = kernel.TruncateRunes(content, 4000)
	case "product":
		// 商品卡 metadata.content 仅存卡片文字摘要，严禁误判为 mediaUrl；直接结构化投影已核对规格与卖点供首轮消费。
		card, _ := anchorcard.ProductFromNode(node)
		activeImgs := anchorcard.ActiveImagesFromProduct(card)
		out["hasMedia"] = len(activeImgs) > 0
		out["activeImageCount"] = len(activeImgs)
		out["productCard"] = compactProductCardProjection(card)
		if sourceCardID := strVal(meta["sourceCardId"]); sourceCardID != "" {
			out["sourceCardId"] = sourceCardID
		}
	case "character":
		// 角色卡 metadata.content 仅存卡片文字摘要，严禁误判为 mediaUrl；直接结构化投影造型、锁词与声音画像。
		card, _ := anchorcard.CharacterFromNode(node)
		activeImgs := anchorcard.ActiveImagesFromCharacter(card)
		_, hasVoice := anchorcard.VoiceSampleFromNode(node)
		out["hasMedia"] = len(activeImgs) > 0
		out["activeImageCount"] = len(activeImgs)
		out["characterCard"] = compactCharacterCardProjection(card, hasVoice)
		if sourceCardID := strVal(meta["sourceCardId"]); sourceCardID != "" {
			out["sourceCardId"] = sourceCardID
		}
	default:
		if content != "" {
			out["hasMedia"] = true
			if !strings.HasPrefix(content, "data:") {
				out["mediaUrl"] = content
			}
		}
	}
	for _, key := range []string{"status", "model", "size", "seconds", "generateAudio", "progress", "errorDetails", "groupId", "taskId"} {
		if value, exists := meta[key]; exists && value != nil {
			outKey := key
			if key == "errorDetails" {
				outKey = "error"
			}
			out[outKey] = value
		}
	}
	prompt := kernel.FirstNonEmpty(strVal(meta["prompt"]), strVal(meta["composerContent"]))
	if prompt == "" && nodeType == "text" {
		prompt = content
	}
	out["prompt"] = kernel.TruncateRunes(prompt, 4000)
	return out
}

func compactProductCardProjection(card anchorcard.ProductCard) map[string]any {
	sellingPoints := make([]string, 0, min(len(card.SellingPoints), 20))
	for i, sp := range card.SellingPoints {
		if i >= 20 {
			break
		}
		if clean := kernel.TruncateRunes(strings.TrimSpace(sp), 200); clean != "" {
			sellingPoints = append(sellingPoints, clean)
		}
	}
	proj := map[string]any{
		"name":          kernel.TruncateRunes(card.Name, 200),
		"sellingPoints": sellingPoints,
	}
	if card.VisualAnchor != "" {
		proj["visualAnchor"] = kernel.TruncateRunes(card.VisualAnchor, 600)
	}
	if card.VerifiedSpecs != "" {
		proj["verifiedSpecs"] = kernel.TruncateRunes(card.VerifiedSpecs, 600)
	}
	if card.AvoidClaims != "" {
		proj["avoidClaims"] = kernel.TruncateRunes(card.AvoidClaims, 600)
	}
	return proj
}

func compactCharacterCardProjection(card anchorcard.CharacterCard, hasVoiceSample bool) map[string]any {
	selectedOutfit := ""
	for _, o := range card.Outfits {
		if o.ID == card.SelectedOutfitID {
			selectedOutfit = kernel.FirstNonEmpty(o.Label, o.ID)
			break
		}
	}
	proj := map[string]any{
		"name":           kernel.TruncateRunes(card.Name, 200),
		"hasVoiceSample": hasVoiceSample,
	}
	if len(card.Aliases) > 0 {
		aliases := make([]string, 0, min(len(card.Aliases), anchorcard.MaxAliases))
		for _, a := range card.Aliases {
			if clean := kernel.TruncateRunes(strings.TrimSpace(a), 80); clean != "" {
				aliases = append(aliases, clean)
			}
		}
		if len(aliases) > 0 {
			proj["aliases"] = aliases
		}
	}
	for _, kv := range []struct {
		key   string
		val   string
		limit int
	}{
		{"role", card.Role, 120},
		{"gender", card.Gender, 40},
		{"age", card.Age, 60},
		{"personality", card.Personality, 400},
		{"appearance", card.Appearance, 600},
		{"bodyStyle", card.BodyStyle, 300},
		{"clothing", card.Clothing, 400},
		{"props", card.Props, 300},
		{"consistencyLock", card.ConsistencyLock, 400},
		{"selectedOutfit", selectedOutfit, 120},
		{"voiceName", card.VoiceName, 120},
		{"voiceLanguage", card.VoiceLanguage, 120},
		{"voiceTimbre", card.VoiceTimbre, 200},
	} {
		if kv.val != "" {
			proj[kv.key] = kernel.TruncateRunes(kv.val, kv.limit)
		}
	}
	return proj
}
