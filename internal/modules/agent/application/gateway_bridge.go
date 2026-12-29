package application

import (
	"context"
	"errors"
	"strings"

	"mfncanvas/internal/modules/agent/application/mediainspect"
	"mfncanvas/internal/modules/agent/application/prompting"
	"mfncanvas/internal/modules/agent/application/toolgate"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// buildSystemPromptSections 收集权限/技能/生成配置并委托纯子包 prompting.Builder 生成带分类边界的系统提示词分段。
func (s *Service) buildSystemPromptSections(ctx context.Context, run *agentdto.AgentRun, state *runState, project agentdto.CanvasProjectSnapshot) []prompting.PromptSection {
	var permMode string
	var hasPerm bool
	if run != nil {
		if perm, err := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID); err == nil {
			permMode = perm.Mode
			hasPerm = true
		}
	}
	var genConfig map[string]any
	if s.ports.Media.Catalog != nil && run != nil {
		if cfg, err := s.ports.Media.Catalog.GenerationConfig(ctx, run.UserID, decodeModelSelection(run.ModelSelectionJSON)); err == nil {
			genConfig = cfg
		}
	}
	builder := s.promptBuilder
	if builder == nil {
		builder = &prompting.Builder{PromptAssetDir: s.cfg.PromptAssetDir, SkillFS: builtinSkillsFS}
	}
	return builder.SystemPromptSections(prompting.SystemPromptInput{
		Project:               project,
		PermissionMode:        permMode,
		HasPermission:         hasPerm,
		MaxCredits:            run.MaxCredits,
		Selection:             decodeModelSelection(run.ModelSelectionJSON),
		ThinkingLevel:         state.ThinkingLevel,
		Prompt:                state.Prompt,
		AgentState:            state.AgentState,
		SelectedNodeIDs:       state.SelectedNodeIDs,
		References:            state.References,
		SkillHints:            state.SkillHints,
		HasAvailableSkills:    len(state.SkillPool) > 0,
		KnowledgeHints:        state.Knowledge.Hints,
		HasAvailableKnowledge: state.Knowledge.Available,
		EnableVideoAnalysis:   state.EnableVideoAnalysis,
		GenerationConfig:      genConfig,
	})
}

// injectInspectedImagesWithSources 调用纯子包 mediainspect 注入已看图多模态消息，并同步维护来源切片用于 Token 分类统计。
func injectInspectedImagesWithSources(
	messages []map[string]any,
	sources []prompting.MessageSource,
	state *runState,
	maxImages int,
) ([]map[string]any, []prompting.MessageSource) {
	if state == nil || (len(state.PendingImageInspections) == 0 && len(state.DeliveredImageBatches) == 0) {
		return messages, sources
	}
	byCallID := mediainspect.CollectInspectionsByCallID(state.DeliveredImageBatches, state.PendingImageInspections)
	outMessages, injectedMask := mediainspect.InjectInspectedImageMessages(messages, byCallID, maxImages)
	if len(sources) == 0 {
		return outMessages, nil
	}
	// 汇总看图阶段已核实的图片尺寸元数据，供上下文用量估算按 url/storageKey 精确查表，
	// 解决 /api/resources/<id>/file 非 data: URL 图片导致整步 7 类上下文明细丢失的问题。
	mediaByLocator := map[string]agentservice.ContextMediaPart{}
	for _, items := range byCallID {
		for _, item := range items {
			if item.Width <= 0 || item.Height <= 0 {
				continue
			}
			part := agentservice.ContextMediaPart{
				Kind:        "image",
				Width:       item.Width,
				Height:      item.Height,
				Bytes:       item.Bytes,
				HasMetadata: true,
			}
			if key := strings.TrimSpace(item.StorageKey); key != "" {
				mediaByLocator[key] = part
			}
			if u := strings.TrimSpace(item.ImageURL); u != "" {
				mediaByLocator[u] = part
			}
		}
	}
	outSources := make([]prompting.MessageSource, 0, len(outMessages))
	srcIdx := 0
	for _, injected := range injectedMask {
		if injected {
			outSources = append(outSources, prompting.MessageSource{
				Category:       agentservice.ContextCategoryCanvasContext,
				MediaByLocator: mediaByLocator,
			})
			continue
		}
		if srcIdx < len(sources) {
			outSources = append(outSources, sources[srcIdx])
			srcIdx++
		} else {
			outSources = append(outSources, prompting.DefaultConversationSource())
		}
	}
	return outMessages, outSources
}

// extractStepSuggestions 读取当前权威工作快照与权限后委托 prompting.ExtractReplySuggestions 过滤快捷建议。
func (s *Service) extractStepSuggestions(ctx context.Context, run *agentdto.AgentRun, state *runState, tail string, exposedTools []map[string]any) []string {
	if run == nil || strings.TrimSpace(tail) == "" {
		return nil
	}
	work, _ := s.ConversationWork(ctx, run.UserID, agentdto.WorkRequest{Project: run.ProjectID, Conversation: run.ConversationID}, "read")
	perm, _ := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID)
	calls, _ := s.store.ListToolCallsByRun(ctx, run.ID)
	allowed := make(map[string]bool, len(exposedTools))
	for _, name := range toolgate.OpenAIToolNames(exposedTools) {
		allowed[name] = true
	}
	waitingID := ""
	if state != nil {
		waitingID = state.WaitingCallID
	}
	return prompting.ExtractReplySuggestions(tail, state.Prompt, work, perm.Mode, calls, allowed, waitingID)
}

func toToolgateDecisions(in map[string]toolDecision) map[string]toolgate.Decision {
	out := make(map[string]toolgate.Decision, len(in))
	for k, v := range in {
		out[k] = toolgate.Decision{
			Name:       v.Name,
			Allowed:    v.Allowed,
			Reason:     v.Reason,
			Conditions: v.Conditions,
		}
	}
	return out
}

// prewriteModelToolBatchFailures 在交付 Pi 之前先持久化本批参数错误或策略拒绝的工具调用回执，
// 合法兄弟调用不受影响继续正常执行一次。
func (s *Service) prewriteModelToolBatchFailures(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	calls []agentdto.BridgeToolCall,
	plan toolgate.BatchPlan,
	exposed map[string]map[string]any,
) error {
	if run == nil || len(calls) == 0 || len(plan.Calls) == 0 {
		return nil
	}
	for index, call := range calls {
		if index >= len(plan.Calls) {
			break
		}
		issue := plan.Calls[index]
		if issue.Kind == "" {
			continue
		}
		callID := strings.TrimSpace(call.ID)
		name := strings.TrimSpace(call.Name)
		if callID == "" || name == "" {
			continue
		}
		canonical := toolgate.ToolCallCanonicalForIssue(call, issue)
		_, created, startErr := s.startToolCallTx(ctx, fence, callID, name, canonical)
		if startErr != nil {
			if errors.Is(startErr, ErrStaleLease) {
				return startErr
			}
			continue
		}
		if !created {
			continue
		}
		var receipt map[string]any
		if issue.Kind == "policy" {
			receipt = toolgate.PolicyRejectReceipt(issue)
		} else {
			receipt = toolgate.ParameterReceipt(name, callID, issue, exposed)
		}
		if _, err := s.finishToolFailureResult(ctx, fence, callID, name, receipt, nil); err != nil {
			if errors.Is(err, ErrStaleLease) {
				return err
			}
		}
	}
	return nil
}
