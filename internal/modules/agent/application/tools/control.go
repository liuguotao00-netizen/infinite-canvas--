package tools

import (
	"context"
)

func isValidPhase(phase string) bool {
	switch phase {
	case "intake", "concept", "script", "breakdown", "references", "storyboard", "video", "audio", "review", "complete":
		return true
	default:
		return false
	}
}

func (r *Registry) setAgentState(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	phase := stringArg(args, "phase")
	if !isValidPhase(phase) {
		return errorResult("invalid_arguments", "phase 无效"), false, nil
	}
	project, err := r.deps.canvas.GetProject(execCtx.Ctx, execCtx.UserID, execCtx.ProjectID)
	if err != nil {
		return nil, false, err
	}
	referenced := append(append([]string{}, stringListArg(args, "approvedNodeIds")...), stringListArg(args, "referenceNodeIds")...)
	for _, nodeID := range referenced {
		if findNode(project.Nodes, nodeID) == nil {
			return map[string]any{"ok": false, "code": "node_not_found", "message": "找不到节点 " + nodeID}, false, nil
		}
	}
	next := map[string]any{}
	for key, value := range execCtx.AgentState {
		next[key] = value
	}
	next["phase"] = phase
	if value := stringArg(args, "brief"); value != "" {
		next["brief"] = value
	}
	if value, ok := numberArg(args, "targetDurationSeconds"); ok {
		next["targetDurationSeconds"] = value
	}
	if value := stringArg(args, "approvedPlan"); value != "" {
		next["approvedPlan"] = value
	}
	if value, ok := args["approvedNodeIds"]; ok {
		next["approvedNodeIds"] = stringListArg(map[string]any{"v": value}, "v")
	}
	if value, ok := args["referenceNodeIds"]; ok {
		next["referenceNodeIds"] = stringListArg(map[string]any{"v": value}, "v")
	}
	if execCtx.OnStateChange != nil {
		if err := execCtx.OnStateChange(next); err != nil {
			return nil, false, err
		}
	}
	execCtx.AgentState = next
	return map[string]any{"ok": true, "state": next}, false, nil
}

func (r *Registry) readSkillFile(ctx context.Context, execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	skillID := stringArg(args, "skillId")
	filePath := stringArg(args, "path")
	if skillID == "" || filePath == "" {
		return errorResult("invalid_arguments", "skillId 与 path 必填"), false, nil
	}
	active := false
	for _, skill := range execCtx.ActiveSkills {
		if skill.ID == skillID && skill.Source == "system" {
			active = true
			break
		}
	}
	if !active {
		return map[string]any{"ok": false, "code": "skill_not_active", "message": "只能读取当前激活的系统 Skill 文件"}, false, nil
	}
	if r.deps.skills == nil {
		return map[string]any{"ok": false, "code": "skill_file_not_found", "message": "Skill 文件读取能力未配置"}, false, nil
	}
	content, err := r.deps.skills.ReadSystemSkillFile(ctx, execCtx.UserID, skillID, filePath)
	if err != nil {
		return map[string]any{"ok": false, "code": "skill_file_not_found", "message": err.Error()}, false, nil
	}
	return map[string]any{"ok": true, "skillId": skillID, "path": filePath, "content": content}, false, nil
}
