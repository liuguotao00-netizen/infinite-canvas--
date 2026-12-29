package service

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

const (
	MaxEventPayloadBytes  = 256 << 10
	MaxToolResultBytes    = 32 << 10
	MaxSessionSnapBytes   = 4 << 20
	MaxPromptContextBytes = 512 << 10
)

// TruncateUTF8 将文本按 UTF-8 rune 边界截断到不超过 limit 字节，并追加截断标记。
func TruncateUTF8(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	const suffix = "\n…[内容已截断]"
	budget := limit - len(suffix)
	if budget <= 0 {
		return suffix
	}
	var b strings.Builder
	size := 0
	for _, r := range value {
		n := utf8.RuneLen(r)
		if size+n > budget {
			break
		}
		b.WriteRune(r)
		size += n
	}
	return b.String() + suffix
}

// SanitizeEventPayload 保证单事件 payload 不超过上限。
func SanitizeEventPayload(payload []byte) json.RawMessage {
	if len(payload) == 0 {
		return json.RawMessage(`{}`)
	}
	if len(payload) <= MaxEventPayloadBytes {
		return append(json.RawMessage(nil), payload...)
	}
	raw, _ := json.Marshal(map[string]any{
		"truncated": TruncateUTF8(string(payload), MaxEventPayloadBytes/2),
	})
	return raw
}

// NormalizeEventKind 只接受终态契约声明的事件 kind；未知或已删除的旧事件统一收敛为 unknown，禁止旧 kind 入库。
func NormalizeEventKind(kind string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case agentdto.EventRunStatus, agentdto.EventMessageStart, agentdto.EventMessageDelta, agentdto.EventMessageEnd,
		agentdto.EventReasoningDelta, agentdto.EventToolStarted, agentdto.EventToolPending, agentdto.EventToolCompleted,
		agentdto.EventToolFailed, agentdto.EventToolDeferred, agentdto.EventTaskFacts, agentdto.EventContextUsage,
		agentdto.EventThinkingAdjusted, agentdto.EventModelRetry, agentdto.EventRouteChanged,
		agentdto.EventCanvasChanged, agentdto.EventCanvasUndone, agentdto.EventCompaction, agentdto.EventWaitingCall,
		agentdto.EventMediaBatchProgress, agentdto.EventMemoryUpdated,
		agentdto.EventRunCompleted, agentdto.EventRunFailed, agentdto.EventRunCancelled:
		return kind
	default:
		return "unknown"
	}
}
