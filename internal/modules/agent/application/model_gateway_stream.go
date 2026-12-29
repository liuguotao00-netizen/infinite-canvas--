package application

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/toolgate"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// modelStreamAttempt 持有单次模型步尝试的纯内存流式状态（仅当前进程内存，不写 PG state_json）：
// 首次收到有效流式 token 时写一次 EventMessageStart 检查点；后续所有 token 仅做内存 SuggestionFence 截断并直推 EventBroker。
type modelStreamAttempt struct {
	startMu        sync.Mutex
	mu             sync.Mutex
	messageID      string
	messageStarted bool
	textFence      bool
	reasoningFence bool
	textRunes      int
	reasoningRunes int
}

func newModelStreamAttempt(messageID string, messageStarted bool) *modelStreamAttempt {
	return &modelStreamAttempt{
		messageID:      strings.TrimSpace(messageID),
		messageStarted: messageStarted && strings.TrimSpace(messageID) != "",
	}
}

func (a *modelStreamAttempt) runes() (int, int) {
	if a == nil {
		return 0, 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.textRunes, a.reasoningRunes
}

func (a *modelStreamAttempt) activeMessageID() string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.messageID
}

func normalizeStreamDeltaKind(kind string) string {
	if strings.EqualFold(strings.TrimSpace(kind), "reasoning") {
		return "reasoning"
	}
	return "text"
}

// emitModelStreamDelta 将同步流式 LLM Gateway 的增量通过纯内存/PubSub 直推至 SSE（event: agent_delta）：
//   - 仅当前消息首次流式到达（尚未发 message_start）时执行一次 fenced PG 事务写入 EventMessageStart 检查点；
//   - 后续全部流式 token 仅做内存 SuggestionFence 截断并调用 EventBroker.PublishDelta——0 PG 写事务、0 行锁、0 state_json 重写。
func (s *Service) emitModelStreamDelta(ctx context.Context, fence agentdto.RunLeaseFence, stream *modelStreamAttempt, kind, delta string) error {
	if delta == "" {
		return nil
	}
	if !fence.Valid() {
		return ErrStaleLease
	}
	if stream == nil {
		stream = newModelStreamAttempt("", false)
	}
	deltaKind := normalizeStreamDeltaKind(kind)

	// 1. 纯内存 SuggestionFence 截断（单码点分隔符不可能跨合法 UTF-8 delta）。
	stream.mu.Lock()
	fenceFlag := &stream.textFence
	if deltaKind == "reasoning" {
		fenceFlag = &stream.reasoningFence
	}
	if *fenceFlag {
		stream.mu.Unlock()
		return nil
	}
	trimmed, _, fenced := strings.Cut(delta, agentservice.SuggestionFence)
	if fenced {
		*fenceFlag = true
	}
	if trimmed == "" {
		stream.mu.Unlock()
		return nil
	}
	started := stream.messageStarted
	messageID := stream.messageID
	stream.mu.Unlock()

	// 2. 仅当前消息首次到达时持久化唯一一次 EventMessageStart 检查点（强制校验 RunLeaseFence）。
	if !started {
		stream.startMu.Lock()
		stream.mu.Lock()
		started = stream.messageStarted
		messageID = stream.messageID
		stream.mu.Unlock()
		if !started {
			_, _, err := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, state *runState, emit func(string, any) error) (map[string]any, error) {
				if state.ActiveMessageID == "" {
					state.ActiveMessageID = uuid.NewString()
				}
				if !state.ActiveMessageStarted {
					state.ActiveMessageStarted = true
					if err := emit(agentdto.EventMessageStart, agentdto.MessageStartPayload{MessageID: state.ActiveMessageID, Role: "assistant"}); err != nil {
						return nil, err
					}
				}
				messageID = state.ActiveMessageID
				return nil, nil
			})
			if err != nil {
				stream.startMu.Unlock()
				return err
			}
			stream.mu.Lock()
			stream.messageID = messageID
			stream.messageStarted = true
			stream.mu.Unlock()
		}
		stream.startMu.Unlock()
	}

	// 3. 纯内存记录本尝试字数并经 EventBroker 非阻塞直推（0 PG 写事务、0 行锁）。
	stream.mu.Lock()
	if deltaKind == "reasoning" {
		stream.reasoningRunes += utf8.RuneCountInString(trimmed)
	} else {
		stream.textRunes += utf8.RuneCountInString(trimmed)
	}
	stream.mu.Unlock()

	s.broker.PublishDelta(agentdto.EphemeralDelta{
		RunID:     fence.RunID,
		MessageID: messageID,
		Kind:      deltaKind,
		Delta:     trimmed,
	})
	return nil
}

func filterReadOnlyTools(items []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		name := ""
		if fn, ok := item["function"].(map[string]any); ok {
			name = stringValue(fn["name"])
		}
		if name == "" {
			name = stringValue(item["name"])
		}
		if name != "" && (agentservice.IsReadOnlyTool(name) || agentservice.IsVisionTool(name)) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func recordProviderContinuity(state *runState, step int, result agentdto.ModelStepResult) {
	if state == nil {
		return
	}
	record := providerContinuityRecord{
		Step: step, Text: result.Text, ResponseItems: cloneMapSlice(result.ResponseItems),
		ThoughtSignatures: map[string]string{},
	}
	for _, call := range result.ToolCalls {
		id := strings.TrimSpace(call.ID)
		if id == "" {
			continue
		}
		record.ToolCallIDs = append(record.ToolCallIDs, id)
		if strings.TrimSpace(call.ThoughtSignature) != "" {
			record.ThoughtSignatures[id] = strings.TrimSpace(call.ThoughtSignature)
		}
	}
	if len(record.ResponseItems) == 0 && len(record.ThoughtSignatures) == 0 {
		return
	}
	next := make([]providerContinuityRecord, 0, len(state.ProviderContinuity)+1)
	for _, item := range state.ProviderContinuity {
		if item.Step != step {
			next = append(next, item)
		}
	}
	next = append(next, record)
	if len(next) > 20 {
		next = next[len(next)-20:]
	}
	state.ProviderContinuity = next
}

func attachProviderContinuity(messages []map[string]any, state *runState) []map[string]any {
	if state == nil || len(state.ProviderContinuity) == 0 {
		return messages
	}
	for _, record := range state.ProviderContinuity {
		idx := -1
		if len(record.ToolCallIDs) > 0 {
			for i, message := range messages {
				if stringValue(message["role"]) != "assistant" {
					continue
				}
				if assistantHasAnyToolCall(message, record.ToolCallIDs) {
					idx = i
				}
			}
		} else if strings.TrimSpace(record.Text) != "" {
			for i, message := range messages {
				if stringValue(message["role"]) == "assistant" && stringValue(message["content"]) == record.Text {
					idx = i
				}
			}
		}
		if idx < 0 {
			continue
		}
		if len(record.ResponseItems) > 0 {
			messages[idx]["responseItems"] = cloneMapSlice(record.ResponseItems)
		}
		if len(record.ThoughtSignatures) > 0 {
			switch calls := messages[idx]["toolCalls"].(type) {
			case []map[string]any:
				for i := range calls {
					if sig := record.ThoughtSignatures[stringValue(calls[i]["id"])]; sig != "" {
						calls[i]["thoughtSignature"] = sig
					}
				}
				messages[idx]["toolCalls"] = calls
			case []any:
				for i := range calls {
					if call, ok := calls[i].(map[string]any); ok {
						if sig := record.ThoughtSignatures[stringValue(call["id"])]; sig != "" {
							call["thoughtSignature"] = sig
						}
					}
				}
				messages[idx]["toolCalls"] = calls
			}
		}
	}
	return messages
}

func assistantHasAnyToolCall(message map[string]any, ids []string) bool {
	wanted := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			wanted[strings.TrimSpace(id)] = true
		}
	}
	if len(wanted) == 0 {
		return false
	}
	switch calls := message["toolCalls"].(type) {
	case []map[string]any:
		for _, call := range calls {
			if wanted[stringValue(call["id"])] {
				return true
			}
		}
	case []any:
		for _, raw := range calls {
			if call, ok := raw.(map[string]any); ok && wanted[stringValue(call["id"])] {
				return true
			}
		}
	}
	return false
}

func cloneMapSlice(input []map[string]any) []map[string]any {
	if len(input) == 0 {
		return nil
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil
	}
	var out []map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// convertToolCallsWithPlan 只消费整步结构检查通过的原生调用；参数错误项保留原调用身份和解析错误/摘要
// 交给 Pi 回放已持久化回执，不再伪造 ID、丢弃无效名称或把坏参数替换为合法空对象。
func convertToolCallsWithPlan(calls []agentdto.BridgeToolCall, plan toolgate.BatchPlan) []agentdto.BridgeToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]agentdto.BridgeToolCall, 0, len(calls))
	for index, call := range calls {
		id := strings.TrimSpace(call.ID)
		name := strings.TrimSpace(call.Name)
		if id == "" || name == "" {
			continue
		}
		raw := toolgate.RawToolArguments(call)
		item := agentdto.BridgeToolCall{ID: id, Name: name, ThoughtSignature: call.ThoughtSignature}
		issue := toolgate.BatchCallIssue{}
		if index < len(plan.Calls) {
			issue = plan.Calls[index]
		}
		errorKind := issue.ErrorKind
		if errorKind == "" {
			_, parseKind, _ := toolgate.ToolCallArgumentsState(call)
			errorKind = parseKind
			if errorKind == "" && len(raw) > agentservice.MaxToolArgumentBytes {
				errorKind = "too_long"
			}
		}
		if errorKind != "" {
			item.ArgumentsError = errorKind
			item.ArgumentsDigest = agentservice.ToolArgumentsDigest(raw)
			out = append(out, item)
			continue
		}
		if strings.TrimSpace(raw) == "" {
			item.Arguments = json.RawMessage(`{}`)
		} else {
			item.Arguments = json.RawMessage(raw)
		}
		out = append(out, item)
	}
	return out
}

func piMessagesContainImages(rawMessages []json.RawMessage) bool {
	for _, raw := range rawMessages {
		var message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(raw, &message) != nil || message.Role != "user" {
			continue
		}
		var parts []map[string]any
		if json.Unmarshal(message.Content, &parts) != nil {
			continue
		}
		for _, part := range parts {
			switch stringValue(part["type"]) {
			case "image", "image_url", "input_image":
				return true
			}
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
