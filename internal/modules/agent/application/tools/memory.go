package tools

import (
	"context"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func memoryToolContext(execCtx *ExecContext) agentdto.MemoryToolContext {
	return agentdto.MemoryToolContext{
		UserID: execCtx.UserID, CanvasID: execCtx.ProjectID, RunID: execCtx.RunID, CallID: execCtx.CallID,
		MemoryMode: execCtx.MemoryMode, ProfileJSON: execCtx.ProfileJSON,
	}
}

func (r *Registry) memorySearch(ctx context.Context, execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	if r.deps.memory == nil {
		return map[string]any{"ok": false, "code": "memory_unavailable", "message": "长期记忆能力未配置"}, false, nil
	}
	query := stringArg(args, "query")
	limit := 0
	if value, ok := numberArg(args, "limit"); ok {
		limit = int(value)
	}
	result, err := r.deps.memory.SearchMemory(ctx, memoryToolContext(execCtx), query, limit)
	if err != nil {
		return nil, false, err
	}
	if result == nil {
		result = map[string]any{"ok": true}
	}
	return result, false, nil
}

func (r *Registry) agentProfileRead(ctx context.Context, execCtx *ExecContext) (map[string]any, bool, error) {
	if r.deps.memory == nil {
		return map[string]any{"ok": false, "code": "memory_unavailable", "message": "长期偏好能力未配置"}, false, nil
	}
	result, err := r.deps.memory.ReadProfile(ctx, memoryToolContext(execCtx))
	if err != nil {
		return nil, false, err
	}
	if result == nil {
		result = map[string]any{"ok": true}
	}
	if _, ok := result["ok"]; !ok {
		result["ok"] = true
	}
	return result, false, nil
}
