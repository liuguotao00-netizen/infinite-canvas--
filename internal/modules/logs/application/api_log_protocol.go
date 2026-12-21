package application

import (
	"strings"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

// protocolAnalyticsMeta 解析任务所用声明式协议对应的插件包、版本与提供方。
func (svc Service) protocolAnalyticsMeta(providerID, digest, bindingJSON string) logsdto.APICallProtocol {
	meta := logsdto.APICallProtocol{}
	if svc.deps.ProtocolAnalyticsMeta == nil {
		return meta
	}
	resolved := svc.deps.ProtocolAnalyticsMeta(strings.TrimSpace(providerID), strings.TrimSpace(digest), strings.TrimSpace(bindingJSON))
	meta.ProtocolPluginID = strings.TrimSpace(resolved.PluginID)
	meta.ProtocolPluginName = strings.TrimSpace(resolved.PluginName)
	meta.ProtocolPluginVersion = strings.TrimSpace(resolved.PluginVersion)
	meta.ProtocolProviderID = strings.TrimSpace(resolved.ProviderID)
	return meta
}
