package application

import (
	"fmt"
	"maps"
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
)

func intentOptionString(options map[string]any, key string) string {
	if options == nil {
		return ""
	}
	raw, exists := options[key]
	if !exists || raw == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(raw))
	if text == "<nil>" {
		return ""
	}
	return text
}

func cloneIntentWithVQuality(intent channelssvc.ModelRequestIntent, vquality string) channelssvc.ModelRequestIntent {
	copied := intent
	options := maps.Clone(intent.Options)
	if options == nil {
		options = map[string]any{}
	}
	options["vquality"] = vquality
	copied.Options = options
	return copied
}

// preserveRawUserVQuality 在合并逻辑模型默认参数后还原用户显式传入的原始 vquality（空则删除），
// 防止 cached.Defaults["vquality"] 覆盖样片创建或升成片场景下的真实用户分辨率意图。
func preserveRawUserVQuality(intent channelssvc.ModelRequestIntent, rawUserVQuality string) channelssvc.ModelRequestIntent {
	copied := intent
	options := maps.Clone(intent.Options)
	if options == nil {
		options = map[string]any{}
	}
	if strings.TrimSpace(rawUserVQuality) == "" {
		delete(options, "vquality")
	} else {
		options["vquality"] = rawUserVQuality
	}
	copied.Options = options
	return copied
}

// resolveRouteVideoDraftIntent 是逻辑模型目录投影、运行时路由解析与管理端路由模拟共用的
// 单一权威视频样片线路解析入口：校验候选线路是否支持样片能力、推导权威目标分辨率并返回归一化后的意图副本。
// supported=false 表示该线路本身不支持视频样片模式；supported=true 且 err!=nil 表示支持但参数/分辨率不满足。
func resolveRouteVideoDraftIntent(
	route channelssvc.CachedLogicalRoute,
	productSpec channelssvc.CapabilitySpec,
	baseIntent channelssvc.ModelRequestIntent,
	rawUserVQuality string,
) (resolved channelssvc.ModelRequestIntent, supported bool, err error) {
	if baseIntent.VideoDraft == nil {
		return baseIntent, true, nil
	}
	routeDraft := channelssvc.CachedRouteVideoDraft(route, productSpec)
	if routeDraft == nil {
		return baseIntent, false, nil
	}
	resolvedRes, draftErr := channelssvc.ResolveVideoDraftResolution(
		&channelssvc.VideoCapabilityConfig{Draft: routeDraft},
		baseIntent.VideoDraft,
		rawUserVQuality,
	)
	if draftErr != nil {
		return baseIntent, true, draftErr
	}
	return cloneIntentWithVQuality(baseIntent, resolvedRes), true, nil
}
