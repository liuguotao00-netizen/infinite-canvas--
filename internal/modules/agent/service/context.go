package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
)

const (
	// defaultBudgetImageTokens 缺少图片宽高元数据时的保守视觉 Token 估算（约 2x2 tile）。
	defaultBudgetImageTokens = 765
	// defaultBudgetMediaTokens 音频/视频多模态分片的保守 Token 估算，避免将 URL/Base64 按文本暴算。
	defaultBudgetMediaTokens = 1024
	// messageStructureTokenOverhead 单条消息角色与协议封装的固定 Token 开销。
	messageStructureTokenOverhead = 8
)

// EstimateFixedContextTokens 按统一 Token 口径估算系统提示、工具定义、工具选择与响应格式的固定上下文开销。
func EstimateFixedContextTokens(counter TokenCounter, systemPrompt string, tools []map[string]any, toolChoice any, responseFormat map[string]any) int {
	if counter == nil {
		counter = HeuristicTokenCounter{}
	}
	total := countBudgetTextTokens(counter, systemPrompt)
	if len(tools) > 0 {
		total += countBudgetJSONTokens(counter, tools)
	}
	if toolChoice != nil {
		total += countBudgetJSONTokens(counter, toolChoice)
	}
	if len(responseFormat) > 0 {
		total += countBudgetJSONTokens(counter, responseFormat)
	}
	return total
}

// TrimContextWindow 按 Token 预算先缩短可重新查询的旧只读工具回执，再按完整轮次丢弃更早的对话。
// 含审批等待、未答表单或任务引用的回执始终保持原样；最新轮次超限时显式返回 false 停止。
func TrimContextWindow(messages []map[string]any, fixedTokens, window, reserve int, counter TokenCounter) ([]map[string]any, bool) {
	trimmed, _, ok := TrimContextWindowMapped(messages, fixedTokens, window, reserve, counter)
	return trimmed, ok
}

// TrimContextWindowMapped 与 TrimContextWindow 行为一致，并返回保留消息到原输入索引的对应关系；
// 被缩短的回执仍对应原索引，计数时按替换后的 Token 计量，被删除轮次不在映射中。
func TrimContextWindowMapped(messages []map[string]any, fixedTokens, window, reserve int, counter TokenCounter) ([]map[string]any, []int, bool) {
	if counter == nil {
		counter = HeuristicTokenCounter{}
	}
	identity := make([]int, len(messages))
	for index := range messages {
		identity[index] = index
	}
	if window <= 0 {
		window = 32768
	}
	if reserve <= 0 {
		reserve = min(4096, window/4)
	}
	if fixedTokens < 0 {
		fixedTokens = 0
	}
	available := window - reserve - fixedTokens - 128
	costs := make([]int, len(messages))
	var starts []int
	for index, message := range messages {
		costs[index] = estimateMessageBudgetTokens(message, counter)
		available -= costs[index]
		if role, _ := message["role"].(string); role == "user" {
			starts = append(starts, index)
		}
	}
	if available >= 0 {
		return messages, identity, true
	}
	// 1) 只缩短最新用户轮次之前、可重新查询且不含待办引用的只读工具回执。
	out := make([]map[string]any, len(messages))
	copy(out, messages)
	lastUserStart := len(out)
	if len(starts) > 0 {
		lastUserStart = starts[len(starts)-1]
	}
	for index := 0; index < lastUserStart; index++ {
		message := out[index]
		if role, _ := message["role"].(string); role != "tool" {
			continue
		}
		name, _ := message["name"].(string)
		if !IsReadOnlyTool(name) || isProtectedToolResult(message["content"]) {
			continue
		}
		if estimateContentBudgetTokens(message["content"], counter) <= 64 {
			continue
		}
		cloned := map[string]any{}
		for key, value := range message {
			cloned[key] = value
		}
		cloned["content"] = `{"_shortened":"旧只读回执已缩短；如仍需请重新调用只读工具"}`
		newCost := estimateMessageBudgetTokens(cloned, counter)
		if newCost < costs[index] {
			available += costs[index] - newCost
			costs[index] = newCost
			out[index] = cloned
		}
	}
	if available >= 0 {
		return out, identity, true
	}
	// 2) 仍超出时从最早完整轮次开始丢弃，保持调用与工具结果成对。
	if len(starts) > 1 {
		prefix := append([]map[string]any(nil), out[:starts[0]]...)
		prefixIndexes := append([]int(nil), identity[:starts[0]]...)
		dropped := 0
		for n := 1; n < len(starts) && available < 0; n++ {
			for j := starts[n-1]; j < starts[n]; j++ {
				role, _ := out[j]["role"].(string)
				if role == "system" || role == "developer" {
					prefix = append(prefix, out[j])
					prefixIndexes = append(prefixIndexes, identity[j])
				} else {
					dropped += costs[j]
				}
			}
			if available+dropped >= 0 {
				trimmed := append([]map[string]any(nil), prefix...)
				trimmed = append(trimmed, out[starts[n]:]...)
				keptIndexes := append([]int(nil), prefixIndexes...)
				keptIndexes = append(keptIndexes, identity[starts[n]:]...)
				return trimmed, keptIndexes, true
			}
		}
	}
	return out, identity, false
}

func estimateMessageBudgetTokens(message map[string]any, counter TokenCounter) int {
	total := messageStructureTokenOverhead
	if name, _ := message["name"].(string); name != "" {
		total += countBudgetTextTokens(counter, name)
	}
	if toolCallID, _ := message["toolCallId"].(string); toolCallID != "" {
		total += countBudgetTextTokens(counter, toolCallID)
	}
	total += estimateContentBudgetTokens(message["content"], counter)
	if reasoning, _ := message["reasoningContent"].(string); reasoning != "" {
		total += countBudgetTextTokens(counter, reasoning)
	}
	if calls := message["toolCalls"]; calls != nil {
		total += countBudgetJSONTokens(counter, calls)
	}
	return total
}

func estimateContentBudgetTokens(content any, counter TokenCounter) int {
	switch typed := content.(type) {
	case nil:
		return 0
	case string:
		return countBudgetTextTokens(counter, typed)
	case []any:
		total := 0
		for _, raw := range typed {
			part, ok := raw.(map[string]any)
			if !ok {
				total += countBudgetJSONTokens(counter, raw)
				continue
			}
			total += estimateContentPartBudgetTokens(part, counter)
		}
		return total
	case []map[string]any:
		total := 0
		for _, part := range typed {
			total += estimateContentPartBudgetTokens(part, counter)
		}
		return total
	default:
		return countBudgetJSONTokens(counter, content)
	}
}

func estimateContentPartBudgetTokens(part map[string]any, counter TokenCounter) int {
	kind, _ := part["type"].(string)
	switch kind {
	case "text", "input_text", "output_text":
		text, _ := part["text"].(string)
		return countBudgetTextTokens(counter, text)
	case "image_url", "image", "input_image":
		return estimateImagePartBudgetTokens(part)
	case "video_url", "video", "input_video", "audio_url", "audio", "input_audio":
		return defaultBudgetMediaTokens
	default:
		if text, ok := part["text"].(string); ok && text != "" {
			return countBudgetTextTokens(counter, text)
		}
		return countBudgetJSONTokens(counter, part)
	}
}

func estimateImagePartBudgetTokens(part map[string]any) int {
	rawURL := ""
	switch typed := part["image_url"].(type) {
	case string:
		rawURL = typed
	case map[string]any:
		rawURL, _ = typed["url"].(string)
	}
	if rawURL == "" {
		rawURL, _ = part["url"].(string)
	}
	if width, height, ok := decodeBudgetImageDimensions(rawURL); ok {
		if tokens, valid := EstimateImageTokens(width, height); valid && tokens > 0 {
			return int(tokens)
		}
	}
	return defaultBudgetImageTokens
}

func decodeBudgetImageDimensions(value string) (int, int, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "data:") {
		return 0, 0, false
	}
	comma := strings.Index(value, ",")
	if comma < 0 {
		return 0, 0, false
	}
	meta := value[5:comma]
	if !strings.HasSuffix(strings.ToLower(meta), ";base64") {
		return 0, 0, false
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(meta, ";base64")))
	if !strings.HasPrefix(mimeType, "image/") {
		return 0, 0, false
	}
	data, err := base64.StdEncoding.DecodeString(value[comma+1:])
	if err != nil || len(data) == 0 {
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func countBudgetTextTokens(counter TokenCounter, text string) int {
	if text == "" {
		return 0
	}
	count := counter.CountText(text)
	if !count.Available {
		count = (HeuristicTokenCounter{}).CountText(text)
	}
	if count.Tokens <= 0 {
		return 0
	}
	return int(math.Ceil(count.Tokens))
}

func countBudgetJSONTokens(counter TokenCounter, value any) int {
	if value == nil {
		return 0
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	return countBudgetTextTokens(counter, string(raw))
}

func isProtectedToolResult(content any) bool {
	raw, err := json.Marshal(content)
	if err != nil {
		return true
	}
	text := string(raw)
	for _, token := range []string{"waiting_approval", "waiting_input", "approvalId", "waitingCallId", "taskId", "pendingApproval", "unanswered"} {
		if strings.Contains(text, token) {
			return true
		}
	}
	return false
}
