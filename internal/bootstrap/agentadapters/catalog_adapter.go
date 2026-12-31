package agentadapters

import (
	"context"

	agentdto "mfncanvas/internal/modules/agent/dto"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// CatalogAdapter 将 channels 模块的模型目录、解析与媒体预检能力适配为 Agent CatalogPort。
// 选模优先级、能力校验、思考档位与视频时长约束规则全部归属 channels 模块，本适配器仅做薄 DTO 投影。
type CatalogAdapter struct {
	Channels channelsapp.Service
}

// ResolveTextModel 解析逻辑模型或系统渠道文本模型，返回能力合同与思考/视觉配置。
func (a CatalogAdapter) ResolveTextModel(ctx context.Context, userID string, selection agentdto.ModelSelection, excludeRouteIDs []string) (agentdto.ResolvedModelInfo, error) {
	info, err := a.Channels.WithContext(ctx).ResolveAgentTextModel(userID, selection.LogicalModelID, selection.ChannelID, selection.ModelKey, excludeRouteIDs)
	if err != nil {
		return agentdto.ResolvedModelInfo{}, err
	}
	return resolvedModelInfoFromChannels(info), nil
}

// ListTextModels 返回当前账号可用的文本模型解析结果（含视觉/图片上限能力），供视频分析等用例选择视觉模型。
func (a CatalogAdapter) ListTextModels(ctx context.Context, userID string) ([]agentdto.ResolvedModelInfo, error) {
	items, err := a.Channels.WithContext(ctx).ListAgentTextModels(userID)
	if err != nil {
		return nil, err
	}
	out := make([]agentdto.ResolvedModelInfo, 0, len(items))
	for _, item := range items {
		out = append(out, resolvedModelInfoFromChannels(item))
	}
	return out, nil
}

// ListMediaModels 查询当前账号可见的媒体模型目录；任何数据库或目录读取错误显式向上透传。
func (a CatalogAdapter) ListMediaModels(ctx context.Context, userID, mode, query, videoOperation string, referenceNodeIDs []string) ([]map[string]any, error) {
	candidates, err := a.Channels.WithContext(ctx).ListAgentMediaCandidates(userID, mode, query, videoOperation, referenceNodeIDs)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, candidate.ToMap())
	}
	return out, nil
}

// PreflightMedia 基于真实模型目录与强类型 CapabilitySpec 校验媒体生成参数；目录读取异常显式返回错误。
func (a CatalogAdapter) PreflightMedia(ctx context.Context, userID string, input map[string]any) (map[string]any, error) {
	result, _, err := a.Channels.WithContext(ctx).PreflightAgentMedia(userID, input)
	return result, err
}

// GenerationConfig 与提交共用 PreflightAgentMedia，禁止用目录首项冒充已选择的模型。
func (a CatalogAdapter) GenerationConfig(ctx context.Context, userID string, selection agentdto.ModelSelection) (map[string]any, error) {
	channels := a.Channels.WithContext(ctx)
	models := map[string]any{"text": firstString(selection.ModelKey, selection.TextModel, selection.LogicalModelID)}
	selections, issues := map[string]any{}, map[string]any{}
	videoDuration := map[string]any{"supported": false}
	for _, mode := range []string{"image", "video", "audio"} {
		pref := selection.Media[mode]
		result, selected, err := channels.PreflightAgentMedia(userID, map[string]any{
			"mode": mode, "logicalModelId": pref.LogicalModelID, "channelId": pref.ChannelID, "modelKey": pref.ModelKey,
		})
		if err != nil {
			return nil, err
		}
		if result["ok"] != true {
			issues[mode] = result["message"]
			continue
		}
		models[mode], selections[mode] = result["model"], result["selection"]
		if mode == "video" {
			if constraint := channelssvc.VideoDurationConstraintForCandidate(selected); constraint != nil {
				videoDuration = constraint
			}
		}
	}
	i, v, audio := selection.Media["image"], selection.Media["video"], selection.Media["audio"]
	return map[string]any{
		"models": models, "selections": selections, "issues": issues,
		"imageQuality": i.Quality, "imageSize": i.Size, "vquality": v.Vquality, "videoSize": v.Size,
		"videoSeconds": v.Seconds, "videoDuration": videoDuration, "videoGenerateAudio": v.GenerateAudio,
		"videoPromptExtend": v.PromptExtend, "videoOutputFormat": v.OutputFormat,
		"videoCameraFixed": v.CameraFixed, "videoReturnLastFrame": v.ReturnLastFrame,
		"audioVoice": audio.Voice, "audioFormat": audio.AudioFormat, "audioSpeed": audio.AudioSpeed,
	}, nil
}

func resolvedModelInfoFromChannels(info channelssvc.AgentTextModelInfo) agentdto.ResolvedModelInfo {
	return agentdto.ResolvedModelInfo{
		RouteID:                 info.RouteID,
		LogicalModelID:          info.LogicalModelID,
		ChannelID:               info.ChannelID,
		ModelKey:                info.ModelKey,
		DisplayName:             info.DisplayName,
		Provider:                info.Provider,
		Config:                  info.Config,
		ContextWindow:           info.ContextWindow,
		MaxTokens:               info.MaxTokens,
		SafeContextWindow:       info.SafeContextWindow,
		SafeMaxTokens:           info.SafeMaxTokens,
		ContextWindowConfigured: info.ContextWindowConfigured,
		BudgetSource:            info.BudgetSource,
		ThinkingLevels:          info.ThinkingLevels,
		ThinkingDefault:         info.ThinkingDefault,
		SupportsThinking:        info.SupportsThinking,
		SupportsImages:          info.SupportsImages,
		MaxImages:               info.MaxImages,
		SupportsNativeTools:     info.SupportsNativeTools,
	}
}
