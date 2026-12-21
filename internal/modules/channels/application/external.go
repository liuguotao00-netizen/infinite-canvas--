package application

import (
	"maps"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
)

// ResolveStoredChannelModelCapability 导出存库能力合同解析，供生成/计费域装配复用。
func (svc Service) ResolveStoredChannelModelCapability(row channelsdto.ChannelModel) (*channelssvc.ModelCapabilityConfig, error) {
	return svc.resolveStoredChannelModelCapability(row)
}

// ResolveLogicalModelForUser 按用户有效分组解析逻辑模型路由。
func (svc Service) ResolveLogicalModelForUser(userID, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.RoutedModel, error) {
	access, err := svc.userGroupAccess(userID)
	if err != nil {
		return nil, settingsservice.BadRequest("用户不存在")
	}
	return svc.ResolveLogicalModel(access, logicalModelID, intent)
}

// ApplyRoutedProviderSelection 将逻辑模型路由结果写回任务输入 config。
func (svc Service) ApplyRoutedProviderSelection(input map[string]any, routed *channelssvc.RoutedModel) map[string]any {
	return applyRoutedProviderSelection(input, routed)
}

// ResolveLogicalModelTaskSelection 解析逻辑模型路由并写回任务输入；图片能力同步 capabilityOptions。
func (svc Service) ResolveLogicalModelTaskSelection(store *gorm.DB, userID, logicalModelID string, input map[string]any, taskType, operation string) (map[string]any, *channelssvc.RoutedModel, error) {
	_ = store
	if input == nil {
		input = map[string]any{}
	}
	intent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, operation)
	routed, err := svc.ResolveLogicalModelForUser(userID, logicalModelID, intent)
	if err != nil {
		return input, nil, err
	}
	if routed == nil {
		return input, nil, settingsservice.BadRequest("所选模型不可用")
	}
	if channelssvc.NormalizeCapability(routed.Intent.Capability) == "image" && routed.Intent.Options != nil {
		input["capabilityOptions"] = maps.Clone(routed.Intent.Options)
	}
	resolved := svc.ApplyRoutedProviderSelection(input, routed)
	return resolved, routed, nil
}

// NormalizeCapabilityConfigForSave 导出能力合同保存前规范化入口。
func (svc Service) NormalizeCapabilityConfigForSave(capability, protocolID, modelName string, raw []byte) ([]byte, error) {
	return svc.normalizeCapabilityConfigForSave(capability, protocolID, modelName, raw)
}
