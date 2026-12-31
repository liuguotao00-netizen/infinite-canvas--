package prompting

import (
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// ExtractFinalReplyTail 一次性严格解包最终回复 ␞ 后的唯一 JSON 对象信封，
// 分别输出经工作快照与权限过滤的快捷建议，以及供记忆子域继续过滤暂存的原始候选草稿。
func ExtractFinalReplyTail(
	raw string,
	userPrompt string,
	work agentdto.WorkSnapshot,
	permissionMode string,
	calls []agentdto.AgentToolCall,
	allowedTools map[string]bool,
	waitingCallID string,
	enableCandidates bool,
) ([]string, []agentdto.MemoryCandidateDraft) {
	if len(raw) > 8192 || strings.TrimSpace(waitingCallID) != "" {
		return nil, nil
	}
	tail, ok := agentservice.ParseFinalReplyTail(raw)
	if !ok {
		return nil, nil
	}
	suggestions := agentservice.FilterSuggestionRows(tail.Suggestions, userPrompt, work, permissionMode, calls, allowedTools)
	var candidates []agentdto.MemoryCandidateDraft
	if enableCandidates && len(tail.MemoryCandidates) > 0 {
		candidates = tail.MemoryCandidates
	}
	return suggestions, candidates
}
