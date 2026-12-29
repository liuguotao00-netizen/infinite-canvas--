package application

import (
	"context"
	"strings"

	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
)

// QueryPlatformTool 是 Codex 与外部直接注册 MCP 的统一只读查询入口。
// 不信任客户端传入的节点内容或结果；每次重新校验用户、项目、当前策略与运行条件。
func (s *Service) QueryPlatformTool(ctx context.Context, user string, d dto.PlatformQuery) (map[string]any, error) {
	if user == "" || strings.TrimSpace(d.Execution) == "" || strings.TrimSpace(d.CallID) == "" || len(d.CallID) > 180 || d.ProjectID == "" || d.ConversationID == "" || strings.TrimSpace(d.Name) == "" || d.Budget < 0 {
		return nil, kernel.BadRequest("无效平台查询")
	}
	if err := s.requireActiveAccount(ctx, user); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(d.Name)
	policy, known := toolcatalog.PolicyFor(name)
	if !known || (!policy.ReadOnly && !policy.Prepare) {
		return nil, kernel.BadRequest("该工具不是只读查询或准备类工具")
	}
	supportsCodex := false
	for _, env := range policy.Environments {
		if env == "external" {
			supportsCodex = true
			break
		}
	}
	if !supportsCodex {
		return nil, kernel.BadRequest("该工具不支持外部平台查询")
	}
	if s.registry == nil {
		return nil, kernel.BadRequest("工具注册表未初始化")
	}
	if err := tools.ValidateArguments(name, d.Args); err != nil {
		return nil, kernel.BadRequest(err.Error())
	}
	if s.ports.Workspace.Canvas == nil {
		return nil, kernel.BadRequest("画布能力未配置")
	}
	snap, err := s.ports.Workspace.Canvas.GetProject(ctx, user, d.ProjectID)
	if err != nil {
		return nil, err
	}
	if snap.ID != d.ProjectID {
		return nil, kernel.BadRequest("画布不存在或无权访问")
	}
	runKey := platformRunKey(user, d.ProjectID, d.ConversationID, strings.TrimSpace(d.Execution))
	toolPolicy, err := s.loadToolPolicy(ctx, runKey, user, "tool")
	if err != nil {
		return nil, kernel.BadRequest("工具配置暂不可用，请稍后重试")
	}
	_, decisions := evaluateTools(toolRuntimeContext(nil), toolPolicy)
	decision, exists := decisions[name]
	if !exists || !decision.Allowed {
		if decision.Reason == toolRejectReasonDisabled {
			return map[string]any{"ok": false, "code": "tool_disabled", "message": "该工具已被管理员禁用"}, nil
		}
		return map[string]any{"ok": false, "code": "tool_unavailable", "message": "该工具当前运行条件未满足"}, nil
	}
	execCtx := &tools.ExecContext{
		Ctx: ctx, UserID: user, RunID: runKey, ConversationID: d.ConversationID, ProjectID: d.ProjectID, CallID: strings.TrimSpace(d.CallID),
		Selection: d.Selection, SelectedNodeIDs: d.SelectedNodeIDs,
		MaxCredits: d.Budget, MaxSteps: d.MaxSteps, MaxGenerationTasks: d.MaxGenerationTasks, MaxVideoSeconds: d.MaxVideoSeconds,
		ReadSnapshot: &snap,
	}
	result, _, err := s.registry.Execute(execCtx, name, d.Args)
	if err != nil {
		return nil, err
	}
	if result == nil {
		result = map[string]any{"ok": true}
	}
	return result, nil
}
