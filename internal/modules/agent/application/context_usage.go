package application

import (
	"context"

	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func remapMessageSources(sources []messageSource, mapping []int, outLen int) []messageSource {
	if outLen <= 0 {
		return nil
	}
	if len(mapping) == 0 && len(sources) == outLen {
		return sources
	}
	out := make([]messageSource, outLen)
	for index := 0; index < outLen; index++ {
		sourceIndex := index
		if len(mapping) > 0 {
			sourceIndex = mapping[index]
		}
		if sourceIndex >= 0 && sourceIndex < len(sources) {
			out[index] = sources[sourceIndex]
		} else {
			out[index] = prompting.DefaultConversationSource()
		}
	}
	return out
}

func promptSectionsFromSpans(text string, spans []promptSectionSpan) []promptSection {
	return prompting.SplitPromptSections(text, spans)
}

// publishModelExecutionOutcome 使用同一尝试的执行事实与供应商实报校准总量：
// 有实报时来源升级为 provider_input 并按比例校准分类；无实报时保留网关初估并补齐可确认预算。
// 多路线逻辑模型若已显式配置安全窗口交集，则收紧预算上界；未显式配置窗口时不以假默认值误算占用率。
func (s *Service) publishModelExecutionOutcome(ctx context.Context, runID, owner string, epoch int64, step, attempt int, model agentdto.ResolvedModelInfo, estimate agentservice.ContextUsageEstimate, trusted bool, result agentdto.ModelStepResult) {
	window := int64(result.ContextWindow)
	maxOutput := int64(result.MaxOutputTokens)
	if model.ContextWindowConfigured && model.SafeContextWindow > 0 {
		safeWin := int64(model.SafeContextWindow)
		if window <= 0 || safeWin < window {
			window = safeWin
		}
	}
	if model.SafeMaxTokens > 0 {
		safeOut := int64(model.SafeMaxTokens)
		if maxOutput <= 0 || safeOut < maxOutput {
			maxOutput = safeOut
		}
	}
	budget, hasBudget := agentservice.ComputeContextInputBudget(window, maxOutput)
	if !hasBudget {
		budget = 0
	}
	available := trusted && estimate.Available
	tokens, breakdown := estimate.Tokens, estimate.Breakdown
	if !available {
		// 恢复已有任务时只采信原尝试已持久化的可信数据，绝不把重新组装的输入冒充原请求。
		stored, err := s.store.ContextUsagesUpTo(ctx, runID, 1<<62)
		if err == nil {
			for _, record := range stored {
				payload := record.Payload
				if payload.Scope != agentdto.ContextUsageScopeModelInput || payload.State != agentdto.ContextUsageStateAvailable {
					continue
				}
				if payload.Step != step || payload.Attempt != attempt || payload.Tokens == nil {
					continue
				}
				tokens = *payload.Tokens
				breakdown = payload.Breakdown
				available = true
				break
			}
		}
	}
	if result.InputTokens != nil {
		target := *result.InputTokens
		var calibrated []agentdto.ContextBreakdownEntry
		if available {
			if entries, err := agentservice.CalibrateContextBreakdown(breakdown, target); err == nil {
				calibrated = entries
			}
		}
		payload := agentservice.NewModelInputAvailable(step, attempt, agentdto.ContextUsageSourceProviderInput, target, calibrated, window, maxOutput, budget)
		_, _ = s.appendPureUsageEvent(ctx, runID, owner, epoch, payload)
		return
	}
	if !available {
		return
	}
	payload := agentservice.NewModelInputAvailable(step, attempt, agentdto.ContextUsageSourceGatewayEstimate, tokens, breakdown, window, maxOutput, budget)
	_, _ = s.appendPureUsageEvent(ctx, runID, owner, epoch, payload)
}
