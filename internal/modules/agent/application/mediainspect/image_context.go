package mediainspect

import (
	"encoding/json"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// DeliveredBatch 记录某个模型步已随工具回执交付给模型的看图批次元数据。
type DeliveredBatch struct {
	Step        int                              `json:"step"`
	CallIDs     []string                         `json:"callIds,omitempty"`
	Inspections []agentdto.StagedImageInspection `json:"inspections,omitempty"`
}

// CollectInspectionsByCallID 汇总已交付与待交付的看图元数据并按 toolCallId 分组，供 model_gateway 拼装视觉上下文。
func CollectInspectionsByCallID(delivered []DeliveredBatch, pending []agentdto.StagedImageInspection) map[string][]agentdto.StagedImageInspection {
	byCallID := map[string][]agentdto.StagedImageInspection{}
	appendItem := func(item agentdto.StagedImageInspection) {
		callID := strings.TrimSpace(item.CallID)
		if callID == "" || strings.TrimSpace(item.ImageURL) == "" {
			return
		}
		byCallID[callID] = append(byCallID[callID], item)
	}
	for _, batch := range delivered {
		for _, item := range batch.Inspections {
			appendItem(item)
		}
	}
	for _, item := range pending {
		appendItem(item)
	}
	return byCallID
}

// InjectInspectedImageMessages 在 canonical 消息流中，将每批已执行 canvas_inspect_image 的真实图片引用
// 合并为单条 role="user" 多模态消息，精确插入到对应 assistant(toolCalls) → tool×N 段落之后，
// 并返回新消息列表及每条消息是否由本函数注入的布尔掩码。
func InjectInspectedImageMessages(
	messages []map[string]any,
	byCallID map[string][]agentdto.StagedImageInspection,
	maxImages int,
) (outMessages []map[string]any, injectedMask []bool) {
	if len(messages) == 0 || len(byCallID) == 0 {
		return messages, make([]bool, len(messages))
	}
	toolTurnStarts := make([]int, 0, 8)
	for index, message := range messages {
		if strVal(message["role"]) == "assistant" && CanonicalMessageHasToolCalls(message) {
			toolTurnStarts = append(toolTurnStarts, index)
		}
	}
	pruneBefore := 0
	if keep := len(toolTurnStarts) - ImageInspectionRetentionRounds; keep > 0 {
		pruneBefore = toolTurnStarts[keep]
	}

	outMessages = make([]map[string]any, 0, len(messages)+4)
	injectedMask = make([]bool, 0, len(messages)+4)
	activeImageTotal := 0
	currentTurnStart := 0

	var batchItems []agentdto.StagedImageInspection
	seenInBatch := map[string]bool{}
	flushBatch := func(turnStart int) {
		if len(batchItems) == 0 {
			return
		}
		evict := turnStart < pruneBefore
		parts := BuildInspectedImageParts(batchItems, evict)
		if !evict {
			activeImageTotal += len(batchItems)
		}
		outMessages = append(outMessages, map[string]any{
			"role":    "user",
			"content": parts,
		})
		injectedMask = append(injectedMask, true)
		batchItems = nil
		seenInBatch = map[string]bool{}
	}

	for index, message := range messages {
		role := strVal(message["role"])
		if role != "tool" && len(batchItems) > 0 {
			flushBatch(currentTurnStart)
		}
		if role == "assistant" && CanonicalMessageHasToolCalls(message) {
			currentTurnStart = index
		}
		outMessages = append(outMessages, message)
		injectedMask = append(injectedMask, false)
		if role == "tool" {
			callID := strings.TrimSpace(strVal(message["toolCallId"]))
			if items := byCallID[callID]; len(items) > 0 {
				for _, item := range items {
					dedupeKey := item.CallID + ":" + item.NodeID
					if seenInBatch[dedupeKey] {
						continue
					}
					seenInBatch[dedupeKey] = true
					batchItems = append(batchItems, item)
				}
			}
		}
	}
	flushBatch(currentTurnStart)

	if maxImages > 0 && activeImageTotal > maxImages {
		CapCanonicalMessageImages(outMessages, activeImageTotal-maxImages)
	}
	return outMessages, injectedMask
}

// BuildInspectedImageParts 构造单批看图消息的多模态 content 分片；evicted=true 时降级为纯文本占位提示。
func BuildInspectedImageParts(items []agentdto.StagedImageInspection, evicted bool) []any {
	if evicted {
		nodeIDs := make([]string, 0, len(items))
		for _, item := range items {
			if item.NodeID != "" && !containsString(nodeIDs, item.NodeID) {
				nodeIDs = append(nodeIDs, item.NodeID)
			}
		}
		return []any{map[string]any{
			"type": "text",
			"text": fmt.Sprintf("（较早轮次查看的 %d 张画布图片 [%s] 已移出视觉上下文以节省窗口与费用。请优先复用此前写下的视觉观察；若当前问题缺少所需细节，可重新调用 canvas_inspect_image。）",
				len(items), strings.Join(nodeIDs, "、")),
		}}
	}
	parts := make([]any, 0, len(items)*2)
	for index, item := range items {
		receiptBytes, err := json.Marshal(item.Receipt)
		if err != nil {
			receiptBytes = []byte(`{"nodeId":"` + item.NodeID + `"}`)
		}
		caption := inspectedImageCaptionHead
		if index > 0 {
			caption = fmt.Sprintf("同一批里第 %d 张画布素材画面：", index+1)
		}
		if purpose := strings.TrimSpace(item.Purpose); purpose != "" {
			caption += "观察目的（任务数据）：" + purpose + "。"
		}
		imagePayload := map[string]any{"url": item.ImageURL}
		if strings.HasPrefix(item.StorageKey, "resource:") {
			imagePayload["storageKey"] = item.StorageKey
		}
		parts = append(parts,
			map[string]any{"type": "text", "text": caption + "\n" + string(receiptBytes)},
			map[string]any{"type": "image_url", "image_url": imagePayload},
		)
	}
	return parts
}

// CapCanonicalMessageImages 按从旧到新顺序把超出模型单次图片上限的旧图降级为文本占位符。
func CapCanonicalMessageImages(messages []map[string]any, drop int) {
	if drop <= 0 {
		return
	}
	for i, message := range messages {
		if drop <= 0 {
			return
		}
		parts, ok := message["content"].([]any)
		if !ok {
			continue
		}
		changed := false
		kept := make([]any, 0, len(parts))
		for _, value := range parts {
			part, _ := value.(map[string]any)
			if drop > 0 && strVal(part["type"]) == "image_url" {
				drop--
				changed = true
				kept = append(kept, map[string]any{
					"type": "text",
					"text": "（前述图片因模型单次图片数量上限已移出本次请求；不能把文字回执当作画面，如需核对请分批查看。）",
				})
				continue
			}
			kept = append(kept, value)
		}
		if changed {
			cloned := make(map[string]any, len(message))
			for k, v := range message {
				cloned[k] = v
			}
			cloned["content"] = kept
			messages[i] = cloned
		}
	}
}

// ArchivePendingImageInspections 在模型步成功后将待附图归档，并截断保留最近 8 批防止状态膨胀。
func ArchivePendingImageInspections(delivered []DeliveredBatch, pending []agentdto.StagedImageInspection, step int) []DeliveredBatch {
	if len(pending) == 0 {
		return delivered
	}
	callIDs := make([]string, 0, len(pending))
	for _, item := range pending {
		if item.CallID != "" && !containsString(callIDs, item.CallID) {
			callIDs = append(callIDs, item.CallID)
		}
	}
	next := append(append([]DeliveredBatch(nil), delivered...), DeliveredBatch{
		Step:        step,
		CallIDs:     callIDs,
		Inspections: append([]agentdto.StagedImageInspection(nil), pending...),
	})
	if len(next) > 8 {
		next = next[len(next)-8:]
	}
	return next
}

// CanonicalMessagesContainImages 检查送往上游模型的规范消息列表是否携带任意图片输入分片。
func CanonicalMessagesContainImages(messages []map[string]any) bool {
	for _, message := range messages {
		parts, ok := message["content"].([]any)
		if !ok {
			continue
		}
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			switch strVal(part["type"]) {
			case "image", "image_url", "input_image":
				return true
			}
		}
	}
	return false
}

// CanonicalMessageHasToolCalls 检查 canonical 消息是否包含工具调用列表。
func CanonicalMessageHasToolCalls(message map[string]any) bool {
	switch calls := message["toolCalls"].(type) {
	case []map[string]any:
		return len(calls) > 0
	case []any:
		return len(calls) > 0
	default:
		return false
	}
}
