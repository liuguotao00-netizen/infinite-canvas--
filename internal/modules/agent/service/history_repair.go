package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/platform/kernel"
)

// ToolReceipt 是修复模型视图时可用的持久工具调用回执（来自 agent_tool_calls，不修改原始会话审计）。
type ToolReceipt struct {
	CallID     string
	Name       string
	Status     string
	Outcome    string
	ResultJSON string
}

type pendingBatchEvidence struct {
	callID string
	name   string
	code   string
}

// RepairToolHistory 只作用于模型请求与恢复视图：
//  1. 新数组返回，不修改原始 Pi 会话或审计；
//  2. 真实终态回执优先于旧占位，同调用 ID 的重复结果去重；
//  3. 无对应 assistant toolCall 的孤立结果降级为数据消息；
//  4. 有审批/表单等待证据时补 approval_deferred；无审批证据但因进程崩溃/断线产生悬挂 toolCall 时，
//     优先用持久终态回执补齐（防重复建单），无回执则补结构化 tool_call_interrupted 占位保证协议配对完整。
func RepairToolHistory(messages []map[string]any, receipts map[string]ToolReceipt) []map[string]any {
	repaired, _ := RepairToolHistoryWithSourceMap(messages, receipts)
	return repaired
}

// RepairToolHistoryWithSourceMap 与 RepairToolHistory 行为一致，并返回每条输出消息对应的原消息索引；
// 新生成的占位回执映射为 -1，替换回执保留原索引，供来源归属沿修复过程保持。
func RepairToolHistoryWithSourceMap(messages []map[string]any, receipts map[string]ToolReceipt) ([]map[string]any, []int) {
	if len(messages) == 0 {
		return messages, nil
	}
	out := make([]map[string]any, 0, len(messages)+2)
	outIndexes := make([]int, 0, len(messages)+2)
	knownCalls := map[string]string{} // callID -> tool name (seen in assistant toolCalls)
	seenResults := map[string]int{}   // callID -> index in out
	// 为了在 assistant 批量调用后补齐结果，跟踪当前批次的 assistant 消息位置与调用。
	type batch struct {
		assistantIndex int
		calls          []map[string]any
	}
	var currentBatch *batch
	flushBatch := func() {
		if currentBatch == nil {
			return
		}
		if currentBatch.assistantIndex >= 0 {
			// 证据：本批次中任一调用结果/真实回执显示审批或表单等待。
			evidence := pendingBatchEvidence{}
			for _, call := range currentBatch.calls {
				callID := stringValue(call["id"])
				if callID == "" {
					continue
				}
				if idx, has := seenResults[callID]; has {
					text, _ := out[idx]["content"].(string)
					code := receiptCode(receipts[callID], text)
					if code == "waiting_approval" || code == "waiting_input" || strings.HasPrefix(code, "approval_") || code == "superseded_by_node" {
						evidence = pendingBatchEvidence{callID: callID, name: stringValue(call["name"]), code: code}
						break
					}
				} else if receipt, ok := receipts[callID]; ok && isWaitingReceipt(receipt) {
					evidence = pendingBatchEvidence{callID: callID, name: stringValue(call["name"]), code: receiptCode(receipt, receipt.ResultJSON)}
					break
				}
			}
			if evidence.callID != "" {
				completedActions := make([]map[string]any, 0, len(currentBatch.calls))
				for _, call := range currentBatch.calls {
					callID := stringValue(call["id"])
					if callID == "" || callID == evidence.callID {
						continue
					}
					idx, done := seenResults[callID]
					if !done {
						continue
					}
					receipt, hasReceipt := receipts[callID]
					content := stringValue(out[idx]["content"])
					if isPlaceholderResult(content) {
						continue
					}
					if hasReceipt && (receipt.Status == "pending" || receipt.Status == "interrupted" || receipt.Status == "") {
						continue
					}
					item := map[string]any{"callId": callID, "name": kernel.FirstNonBlankRaw(stringValue(call["name"]), receipt.Name)}
					if receipt.Outcome != "" {
						item["outcome"] = receipt.Outcome
					}
					if parsed := resultJSONPayload(content); parsed != nil {
						if outcome := stringValue(parsed["outcome"]); outcome != "" && item["outcome"] == nil {
							item["outcome"] = outcome
						}
						if summary := kernel.FirstNonBlankRaw(stringValue(parsed["message"]), stringValue(parsed["summary"])); summary != "" {
							item["summary"] = summary
						}
					}
					completedActions = append(completedActions, item)
				}
				for _, call := range currentBatch.calls {
					callID := stringValue(call["id"])
					if callID == "" {
						continue
					}
					if _, has := seenResults[callID]; has {
						continue
					}
					name := stringValue(call["name"])
					if name == "" {
						name = evidence.name
					}
					deferred := map[string]any{
						"ok": false, "code": "approval_deferred", "deferred": true,
						"message": "审批暂停未执行", "requiredAction": "resend",
						"reason": "同批前序调用进入审批或表单等待，本调用未执行，请在结果明确后重新发送",
					}
					if len(completedActions) > 0 {
						deferred["completedActions"] = completedActions
					}
					raw, _ := json.Marshal(deferred)
					out = append(out, map[string]any{
						"role": "tool", "toolCallId": callID, "name": name, "content": string(raw),
					})
					outIndexes = append(outIndexes, -1)
					seenResults[callID] = len(out) - 1
				}
			} else {
				// 无审批证据但存在悬挂未配对 toolCall（进程崩溃/断线半批中断）：
				// 优先使用持久化终态回执补齐（杜绝重复建单），确实无回执的补结构化中断占位保证协议严格配对。
				for _, call := range currentBatch.calls {
					callID := stringValue(call["id"])
					if callID == "" {
						continue
					}
					if _, has := seenResults[callID]; has {
						continue
					}
					name := stringValue(call["name"])
					receipt, hasReceipt := receipts[callID]
					if hasReceipt && strings.TrimSpace(receipt.ResultJSON) != "" &&
						(receipt.Status == "completed" || receipt.Status == "failed" || receipt.Status == "deferred") {
						if name == "" {
							name = receipt.Name
						}
						out = append(out, map[string]any{
							"role": "tool", "toolCallId": callID, "name": name, "content": strings.TrimSpace(receipt.ResultJSON),
						})
						outIndexes = append(outIndexes, -1)
						seenResults[callID] = len(out) - 1
						continue
					}
					interrupted := map[string]any{
						"ok": false, "code": "tool_call_interrupted", "interrupted": true,
						"message":        "前一次执行在本工具返回前中断，未确认是否已完成；请先核对画布或任务当前状态再决定是否重试",
						"requiredAction": "review",
					}
					raw, _ := json.Marshal(interrupted)
					out = append(out, map[string]any{
						"role": "tool", "toolCallId": callID, "name": name, "content": string(raw),
					})
					outIndexes = append(outIndexes, -1)
					seenResults[callID] = len(out) - 1
				}
			}
		}
		currentBatch = nil
	}
	for originalIndex, original := range messages {
		if original == nil {
			continue
		}
		message := cloneMessageMap(original)
		role := stringValue(message["role"])
		switch role {
		case "assistant":
			flushBatch()
			calls := extractAssistantToolCalls(message)
			for _, call := range calls {
				id := stringValue(call["id"])
				if id != "" {
					knownCalls[id] = stringValue(call["name"])
				}
			}
			out = append(out, message)
			outIndexes = append(outIndexes, originalIndex)
			if len(calls) > 0 {
				currentBatch = &batch{assistantIndex: len(out) - 1, calls: calls}
			}
		case "tool":
			callID := stringValue(message["toolCallId"])
			_, known := knownCalls[callID]
			if callID == "" || !known {
				// 孤立工具结果：降级为数据消息，不伪装成新的用户指令。
				downgraded := map[string]any{
					"role":    "user",
					"content": "[孤立工具结果（无对应调用，仅作历史数据）] " + stringValue(message["content"]),
				}
				out = append(out, downgraded)
				outIndexes = append(outIndexes, originalIndex)
				continue
			}
			if prevIdx, duplicate := seenResults[callID]; duplicate {
				// 重复结果去重：真实终态回执优先。
				if shouldReplaceReceipt(out[prevIdx], message, receipts[callID]) {
					out[prevIdx] = message
				}
				continue
			}
			normalized := message
			if receipt, ok := receipts[callID]; ok {
				if replacement, replace := receiptReplacement(message, receipt); replace {
					normalized = replacement
				}
			}
			out = append(out, normalized)
			outIndexes = append(outIndexes, originalIndex)
			seenResults[callID] = len(out) - 1
		default:
			flushBatch()
			out = append(out, message)
			outIndexes = append(outIndexes, originalIndex)
		}
	}
	flushBatch()
	return out, outIndexes
}

func cloneMessageMap(input map[string]any) map[string]any {
	raw, err := json.Marshal(input)
	if err != nil {
		return input
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return input
	}
	// 保持 canonical 消息中 toolCalls 的切片元素类型，避免下游按 []map[string]any 读取时丢失。
	if rawCalls, ok := out["toolCalls"].([]any); ok {
		calls := make([]map[string]any, 0, len(rawCalls))
		for _, item := range rawCalls {
			if object, ok := item.(map[string]any); ok {
				calls = append(calls, object)
			}
		}
		out["toolCalls"] = calls
	}
	return out
}

func extractAssistantToolCalls(message map[string]any) []map[string]any {
	var calls []map[string]any
	switch raw := message["toolCalls"].(type) {
	case []map[string]any:
		calls = raw
	case []any:
		for _, item := range raw {
			if object, ok := item.(map[string]any); ok {
				calls = append(calls, object)
			}
		}
	}
	return calls
}

func receiptCode(receipt ToolReceipt, content string) string {
	if strings.TrimSpace(receipt.Status) == "pending" {
		if code := resultJSONCode(receipt.ResultJSON); code != "" {
			return code
		}
		return "needs_review"
	}
	if code := resultJSONCode(receipt.ResultJSON); code != "" {
		return code
	}
	return resultJSONCode(content)
}

func resultJSONCode(text string) string {
	payload := resultJSONPayload(text)
	if payload == nil {
		return ""
	}
	return stringValue(payload["code"])
}

func resultJSONPayload(text string) map[string]any {
	text = strings.TrimSpace(text)
	if text == "" || text[0] != '{' {
		return nil
	}
	var payload map[string]any
	if json.Unmarshal([]byte(text), &payload) != nil {
		return nil
	}
	return payload
}

func isWaitingReceipt(receipt ToolReceipt) bool {
	code := receiptCode(receipt, "")
	return code == "waiting_approval" || code == "waiting_input" || code == "approval_deferred" || strings.HasPrefix(code, "approval_")
}

func isPlaceholderResult(text string) bool {
	code := resultJSONCode(text)
	switch code {
	case "waiting_approval", "waiting_input", "approval_deferred", "needs_review", "approval_rejected", "approval_expired", "approval_invalidated", "superseded_by_node":
		return true
	}
	return strings.Contains(text, `"waitingApproval":true`) || strings.Contains(text, `"pending":true`)
}

func shouldReplaceReceipt(existing, candidate map[string]any, receipt ToolReceipt) bool {
	existingText := stringValue(existing["content"])
	candidateText := stringValue(candidate["content"])
	existingPlaceholder := isPlaceholderResult(existingText)
	candidatePlaceholder := isPlaceholderResult(candidateText)
	if receipt.Status == "completed" || receipt.Status == "failed" || receipt.Status == "deferred" {
		// 真实终态优先于占位；两者都不是占位时保留先到的真实业务回执。
		return existingPlaceholder && !candidatePlaceholder
	}
	if existingPlaceholder && !candidatePlaceholder {
		return true
	}
	return false
}

func receiptReplacement(message map[string]any, receipt ToolReceipt) (map[string]any, bool) {
	if strings.TrimSpace(receipt.ResultJSON) == "" {
		return message, false
	}
	current := stringValue(message["content"])
	// 终态真实回执覆盖旧占位；非终态 pending 不把已明确的终态覆盖回占位。
	terminal := receipt.Status == "completed" || receipt.Status == "failed" || receipt.Status == "deferred"
	if terminal && isPlaceholderResult(current) {
		replaced := cloneMessageMap(message)
		content := strings.TrimSpace(receipt.ResultJSON)
		if receipt.Status == "deferred" {
			var payload map[string]any
			if json.Unmarshal([]byte(content), &payload) == nil {
				payload["deferred"] = true
				if _, exists := payload["requiredAction"]; !exists {
					payload["requiredAction"] = "resend"
				}
				if raw, err := json.Marshal(payload); err == nil {
					content = string(raw)
				}
			}
		}
		replaced["content"] = content
		if receipt.Name != "" {
			replaced["name"] = receipt.Name
		}
		return replaced, true
	}
	if !terminal && strings.TrimSpace(current) == "" {
		replaced := cloneMessageMap(message)
		replaced["content"] = strings.TrimSpace(receipt.ResultJSON)
		return replaced, true
	}
	// 占位 waiting_approval 的统一非错误文案：避免把等待显示为失败。
	if isPlaceholderResult(current) {
		var payload map[string]any
		if json.Unmarshal([]byte(current), &payload) == nil {
			if payload["ok"] == false && resultJSONCode(current) == "waiting_approval" {
				payload["pending"] = true
				payload["pendingCode"] = "waiting_approval"
				delete(payload, "ok")
				if raw, err := json.Marshal(payload); err == nil {
					replaced := cloneMessageMap(message)
					replaced["content"] = string(raw)
					return replaced, true
				}
			}
		}
	}
	return message, false
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
