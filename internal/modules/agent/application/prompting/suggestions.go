package prompting

import (
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// ExtractReplySuggestions 按当前权威工作快照、会话权限、本轮工具调用与允许工具集过滤模型回复中的快捷建议。
// 纯函数零 DB 依赖；当存在等待表单或候选超长/空数组时直接返回 nil。
func ExtractReplySuggestions(
	raw string,
	userPrompt string,
	work agentdto.WorkSnapshot,
	permissionMode string,
	calls []agentdto.AgentToolCall,
	allowedTools map[string]bool,
	waitingCallID string,
) []string {
	if len(raw) > 4096 || strings.TrimSpace(raw) == "[]" || strings.TrimSpace(waitingCallID) != "" {
		return nil
	}
	return agentservice.FilterSuggestions(raw, userPrompt, work, permissionMode, calls, allowedTools)
}
