package application

import (
	"context"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/service"
)

// 只在存在候选时重读当前权威事实。查询失败宁可无推荐，不影响原回复，也不执行任何工具。
func (s *Service) replySuggestions(ctx context.Context, run *dto.AgentRun, state *runState, raw string, tools []map[string]any) []string {
	if len(raw) > 4096 || strings.TrimSpace(raw) == "[]" || state.WaitingCallID != "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	work, err := s.ConversationWork(ctx, run.UserID, dto.WorkRequest{Project: run.ProjectID, Conversation: run.ConversationID}, "read")
	if err != nil {
		return nil
	}
	permission, err := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID)
	if err != nil {
		return nil
	}
	calls, err := s.store.ListToolCallsByRun(ctx, run.ID)
	if err != nil {
		return nil
	}
	allowed := map[string]bool{}
	for _, tool := range tools {
		allowed[toolNameFromOpenAIItem(tool)] = true
	}
	return service.FilterSuggestions(raw, state.Prompt, work, permission.Mode, calls, allowed)
}
