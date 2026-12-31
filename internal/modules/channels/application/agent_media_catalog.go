package application

import (
	"errors"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// ResolveAgentTextModel 解析逻辑模型或系统渠道文本模型，返回能力合同与思考/视觉配置。
func (svc Service) ResolveAgentTextModel(userID, logicalModelID, channelID, modelKey string, excludeRouteIDs []string) (channelssvc.AgentTextModelInfo, error) {
	if svc.store == nil {
		return channelssvc.AgentTextModelInfo{}, errors.New("存储未配置")
	}
	logicalID := strings.TrimSpace(logicalModelID)
	chID := strings.TrimSpace(channelID)
	mKey := strings.TrimSpace(modelKey)
	var channelModel channelsdto.ChannelModel
	var resolvedConfig map[string]any
	var routeID, displayName string
	var contextBudget channelssvc.LogicalTextContextBudget
	var hasBudget bool
	switch {
	case logicalID != "":
		routed, err := svc.ResolveLogicalModelForUserExcluding(userID, logicalID, channelssvc.ModelRequestIntent{Capability: "text"}, excludeRouteIDs)
		if err != nil {
			return channelssvc.AgentTextModelInfo{}, err
		}
		if routed == nil {
			return channelssvc.AgentTextModelInfo{}, errors.New("所选逻辑模型不可用")
		}
		resolved := svc.ApplyRoutedProviderSelection(map[string]any{"mode": "text", "config": map[string]any{}}, routed)
		resolvedConfig, _ = resolved["config"].(map[string]any)
		channelModel, routeID = routed.ChannelModel, routed.Route.ID
		displayName = channelssvc.AdminFirstNonEmpty(routed.ChannelModel.DisplayName, routed.LogicalModel.Name, routed.ChannelModel.ModelKey)
		contextBudget, hasBudget = svc.logicalTextContextBudget(userID, logicalID, excludeRouteIDs)
	case chID != "" && mKey != "":
		input := map[string]any{"mode": "text", "config": map[string]any{"channelId": chID, "model": mKey}}
		resolved, err := svc.ResolveSystemChannelModelSelection(svc.store, svc.IsDeclarativeProtocol, Actor{ID: userID}, input, "canvas_text", "agent_text")
		if err != nil {
			return channelssvc.AgentTextModelInfo{}, err
		}
		resolvedConfig, _ = resolved["config"].(map[string]any)
		row, found, err := channelssvc.GetChannelModel(svc.store, chID, mKey)
		if err != nil {
			return channelssvc.AgentTextModelInfo{}, err
		}
		if !found {
			return channelssvc.AgentTextModelInfo{}, errors.New("指定的文本模型不存在")
		}
		loaded, ok, loadErr := channelssvc.LoadChannelModelForGeneration(svc.store, row.ID, row.ChannelID, row.ModelKey)
		if loadErr != nil {
			return channelssvc.AgentTextModelInfo{}, loadErr
		}
		channelModel = row
		if ok {
			channelModel = loaded
		}
		displayName = channelssvc.AdminFirstNonEmpty(channelModel.DisplayName, channelModel.ModelKey)
	default:
		return channelssvc.AgentTextModelInfo{}, errors.New("缺少文本模型选择")
	}
	profile, err := svc.ResolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return channelssvc.AgentTextModelInfo{}, err
	}
	info := svc.buildAgentTextModelInfo(routeID, logicalID, channelModel, displayName, resolvedConfig, profile)
	if hasBudget {
		channelssvc.ApplyContextBudgetToAgentTextModel(&info, contextBudget)
	}
	return info, nil
}

// logicalTextContextBudget 聚合逻辑模型所有可用候选 text 路线的最小安全上下文窗口交集。
func (svc Service) logicalTextContextBudget(userID, logicalID string, excludeRouteIDs []string) (channelssvc.LogicalTextContextBudget, bool) {
	access, err := svc.userGroupAccess(userID)
	if err != nil {
		return channelssvc.LogicalTextContextBudget{}, false
	}
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return channelssvc.LogicalTextContextBudget{}, false
	}
	cached, visible := svc.groupLogicalModel(access, snapshot.Models[logicalID])
	if !visible {
		return channelssvc.LogicalTextContextBudget{}, false
	}
	excluded := make(map[string]bool, len(excludeRouteIDs))
	for _, id := range excludeRouteIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			excluded[trimmed] = true
		}
	}
	intent := channelssvc.ResolveModelRequestIntent(cached.ProductSpec, channelssvc.ModelRequestIntent{Capability: "text"}, cached.Defaults)
	eligible := svc.eligibleLogicalRoutes(access, cached.Routes, intent, cached.Model.PricePolicy, excluded)
	if len(eligible) == 0 {
		return channelssvc.LogicalTextContextBudget{}, false
	}
	return svc.computeEligibleRoutesContextBudget(eligible), true
}

func (svc Service) computeEligibleRoutesContextBudget(eligible []channelssvc.CachedLogicalRoute) channelssvc.LogicalTextContextBudget {
	budgets := make([]channelssvc.LogicalTextRouteBudget, 0, len(eligible))
	for _, candidate := range eligible {
		prof, profErr := svc.ResolveStoredChannelModelCapability(candidate.ChannelModel)
		if profErr != nil || prof == nil || prof.Text == nil {
			budgets = append(budgets, channelssvc.LogicalTextRouteBudget{})
			continue
		}
		budgets = append(budgets, channelssvc.LogicalTextRouteBudget{
			ContextWindow: prof.Text.ContextWindowTokens,
			MaxTokens:     prof.Text.MaxOutputTokens,
		})
	}
	return channelssvc.ComputeLogicalTextContextBudget(budgets, true)
}

// ListAgentTextModels 批量列出当前用户可用的文本模型（含视觉/图片上限能力），
// 直接复用内存路由快照与单次目录查询，消除逐模型 N+1 查库与静默吞错。
func (svc Service) ListAgentTextModels(userID string) ([]channelssvc.AgentTextModelInfo, error) {
	if svc.store == nil {
		return nil, errors.New("存储未配置")
	}
	actor := Actor{ID: userID}
	access, err := svc.userGroupAccess(actor.ID)
	if err != nil {
		return nil, err
	}
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	out := []channelssvc.AgentTextModelInfo{}
	seen := map[string]bool{}
	appendUnique := func(info channelssvc.AgentTextModelInfo) {
		key := info.RouteID + "|" + info.LogicalModelID + "|" + info.ChannelID + "|" + info.ModelKey
		if !seen[key] {
			seen[key] = true
			out = append(out, info)
		}
	}
	textIntent := channelssvc.ModelRequestIntent{Capability: "text"}
	for _, id := range snapshot.Ordered {
		cached, visible := svc.groupLogicalModel(access, snapshot.Models[id])
		if !visible || channelssvc.NormalizeCapability(cached.Model.Capability) != "text" {
			continue
		}
		intent := channelssvc.ResolveModelRequestIntent(cached.ProductSpec, textIntent, cached.Defaults)
		if !MatchCapability(cached.ProductSpec, intent).Matched {
			continue
		}
		eligible := svc.eligibleLogicalRoutes(access, cached.Routes, intent, cached.Model.PricePolicy, nil)
		if len(eligible) == 0 {
			continue
		}
		chosen := eligible[0]
		var priceTier *channelsdto.ChannelModelPriceTier
		switch cached.Model.PricePolicy {
		case "channel":
			priceTier = channelssvc.ChannelModelPriceTierForIntent(chosen.ChannelModel, intent, chosen.CapabilitySpec)
			if priceTier == nil || !channelssvc.ChannelModelHasCompatibleCostTier(chosen.ChannelModel, intent, chosen.CapabilitySpec) {
				continue
			}
		case "unified":
			priceTier = channelssvc.ChannelModelCostTierForIntent(chosen.ChannelModel, intent, chosen.CapabilitySpec)
			if priceTier == nil {
				continue
			}
		default:
			continue
		}
		routed := &channelssvc.RoutedModel{
			LogicalModel: cached.Model, Revision: cached.Revision, Route: chosen.Route,
			ChannelModel: chosen.ChannelModel, CapabilitySpec: chosen.CapabilitySpec,
			PriceTier: priceTier, Defaults: cached.Defaults, Intent: intent,
		}
		resolved := svc.ApplyRoutedProviderSelection(map[string]any{"mode": "text", "config": map[string]any{}}, routed)
		resolvedConfig, _ := resolved["config"].(map[string]any)
		profile, profileErr := svc.ResolveStoredChannelModelCapability(chosen.ChannelModel)
		if profileErr != nil {
			return nil, profileErr
		}
		displayName := channelssvc.AdminFirstNonEmpty(chosen.ChannelModel.DisplayName, cached.Model.Name, chosen.ChannelModel.ModelKey)
		info := svc.buildAgentTextModelInfo(chosen.Route.ID, cached.Model.ID, chosen.ChannelModel, displayName, resolvedConfig, profile)
		channelssvc.ApplyContextBudgetToAgentTextModel(&info, svc.computeEligibleRoutesContextBudget(eligible))
		appendUnique(info)
	}
	catalog, err := svc.ModelCatalogForUser(actor, &channelssvc.ModelCatalogIntent{Capability: "text"})
	if err != nil {
		return nil, err
	}
	if catalog != nil {
		for _, channel := range catalog.Channels {
			for _, model := range channel.Models {
				if !model.Available || channelssvc.NormalizeCapability(model.Capability) != "text" {
					continue
				}
				profile := model.ParsedCapability
				if profile == nil {
					continue
				}
				cm := channelsdto.ChannelModel{
					ID: model.ID, ChannelID: channel.ID, ModelKey: model.ModelKey,
					DisplayName: model.DisplayName, Protocol: model.Protocol,
				}
				cfg := map[string]any{"channelId": channel.ID, "model": model.ModelKey}
				displayName := channelssvc.AdminFirstNonEmpty(model.DisplayName, model.ModelKey)
				appendUnique(svc.buildAgentTextModelInfo("", "", cm, displayName, cfg, profile))
			}
		}
	}
	return out, nil
}

func (svc Service) buildAgentTextModelInfo(routeID, logicalID string, cm channelsdto.ChannelModel, displayName string, resolvedConfig map[string]any, profile *channelssvc.ModelCapabilityConfig) channelssvc.AgentTextModelInfo {
	levels, defaultLevel, supports := channelssvc.ThinkingFromProfile(profile)
	contextWindow, maxTokens, maxImages, supportsImages := 0, 0, 0, false
	if profile != nil && profile.Text != nil {
		contextWindow, maxTokens = profile.Text.ContextWindowTokens, profile.Text.MaxOutputTokens
		maxImages = profile.Text.References.MaxImages
		supportsImages = maxImages > 0
	}
	info := channelssvc.AgentTextModelInfo{
		RouteID: routeID, LogicalModelID: logicalID, ChannelID: cm.ChannelID, ModelKey: cm.ModelKey,
		DisplayName: displayName, Provider: cm.Protocol, Config: channelssvc.SanitizeResolvedModelConfig(resolvedConfig),
		ContextWindow: contextWindow, MaxTokens: maxTokens,
		ThinkingLevels: levels, ThinkingDefault: defaultLevel, SupportsThinking: supports,
		SupportsImages: supportsImages, MaxImages: maxImages,
		SupportsNativeTools: svc.AgentToolCapable(cm.Protocol),
	}
	budget := channelssvc.ComputeLogicalTextContextBudget([]channelssvc.LogicalTextRouteBudget{
		{ContextWindow: contextWindow, MaxTokens: maxTokens},
	}, false)
	channelssvc.ApplyContextBudgetToAgentTextModel(&info, budget)
	return info
}

// ListAgentMediaCandidates 返回强类型媒体模型候选目录；所有数据库/目录错误显式向上透传。
func (svc Service) ListAgentMediaCandidates(userID, mode, query, videoOperation string, referenceNodeIDs []string) ([]channelssvc.AgentMediaCandidate, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return nil, errors.New("mode 不能为空")
	}
	operation := strings.TrimSpace(videoOperation)
	intent := &channelssvc.ModelRequestIntent{Capability: mode, Operation: operation}
	catalogIntent := &channelssvc.ModelCatalogIntent{Capability: mode}
	if len(referenceNodeIDs) > 0 && (mode == "image" || (mode == "video" && (operation == "" || operation == "image_to_video" || operation == "reference_to_video"))) {
		intent.Inputs = map[string]int{"image": len(referenceNodeIDs)}
	}
	actor := Actor{ID: userID}
	candidates := []channelssvc.AgentMediaCandidate{}
	seen := map[string]bool{}
	queryLower := strings.ToLower(strings.TrimSpace(query))

	logicalModels, err := svc.PublicLogicalModelsForUser(actor, intent)
	if err != nil {
		return nil, err
	}
	for _, model := range logicalModels {
		if channelssvc.NormalizeCapability(model.Capability) != channelssvc.NormalizeCapability(mode) || seen["logical:"+model.ID] {
			continue
		}
		seen["logical:"+model.ID] = true
		label := channelssvc.AdminFirstNonEmpty(model.Name, model.Code, model.ID)
		if queryLower != "" && !strings.Contains(strings.ToLower(label+" "+model.Code+" "+model.ID), queryLower) {
			continue
		}
		specCopy := model.CapabilitySpec
		candidates = append(candidates, channelssvc.AgentMediaCandidate{
			Selection:   channelssvc.AgentMediaModelSelection{Kind: "logical", LogicalModelID: model.ID},
			Model:       channelssvc.AdminFirstNonEmpty(model.Code, model.ID),
			Label:       label,
			Capability:  mode,
			Available:   model.Available,
			LogicalSpec: &specCopy,
			Defaults:    model.DefaultOptions,
		})
	}
	catalog, err := svc.ModelCatalogForUser(actor, catalogIntent)
	if err != nil {
		return nil, err
	}
	if catalog != nil {
		for _, channel := range catalog.Channels {
			channelLabel := channelssvc.AdminFirstNonEmpty(channel.DisplayName, channel.Name)
			for _, model := range channel.Models {
				key := "channel:" + channel.ID + ":" + model.ModelKey
				if channelssvc.NormalizeCapability(model.Capability) != channelssvc.NormalizeCapability(mode) || seen[key] {
					continue
				}
				seen[key] = true
				fullLabel := channelssvc.AdminFirstNonEmpty(model.DisplayName, model.ModelKey)
				if channelLabel != "" {
					fullLabel += " · " + channelLabel
				}
				if queryLower != "" && !strings.Contains(strings.ToLower(fullLabel+" "+model.ModelKey+" "+channel.ID), queryLower) {
					continue
				}
				candidates = append(candidates, channelssvc.AgentMediaCandidate{
					Selection:        channelssvc.AgentMediaModelSelection{Kind: "channel", ChannelID: channel.ID, ModelKey: model.ModelKey},
					Model:            model.ModelKey,
					ChannelID:        channel.ID,
					Label:            fullLabel,
					Capability:       mode,
					Protocol:         model.Protocol,
					Available:        model.Available,
					ChannelConfig:    model.ParsedCapability,
					ChannelConfigMap: model.CapabilityConfig,
					PriceLabel:       model.PriceLabel,
					Defaults:         model.DefaultOptions,
				})
			}
		}
	}
	return candidates, nil
}

// PreflightAgentMedia 基于强类型媒体模型目录执行参数预检并返回命中候选。
func (svc Service) PreflightAgentMedia(userID string, input map[string]any) (map[string]any, *channelssvc.AgentMediaCandidate, error) {
	mode := strings.ToLower(strings.TrimSpace(strings.TrimSpace(asStringValue(input["mode"]))))
	if mode != "image" && mode != "video" && mode != "audio" {
		return map[string]any{"ok": false, "code": "invalid_mode", "message": "mode 必须是 image/video/audio"}, nil, nil
	}
	candidates, err := svc.ListAgentMediaCandidates(userID, mode, "", "", nil)
	if err != nil {
		return nil, nil, err
	}
	result, selected := channelssvc.PreflightMediaCandidates(mode, input, candidates, MatchCapability)
	return result, selected, nil
}

func asStringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
