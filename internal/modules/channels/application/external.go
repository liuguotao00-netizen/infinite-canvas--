package application

import (
	"context"
	"maps"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// ResolveStoredChannelModelCapability 导出存库能力合同解析，供生成/计费域装配复用。
func (svc Service) ResolveStoredChannelModelCapability(row channelsdto.ChannelModel) (*channelssvc.ModelCapabilityConfig, error) {
	return svc.resolveStoredChannelModelCapability(row)
}

// ResolveLogicalModelForUser 按用户有效分组解析逻辑模型路由。
func (svc Service) ResolveLogicalModelForUser(userID, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.RoutedModel, error) {
	access, err := svc.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	return svc.ResolveLogicalModel(access, logicalModelID, intent)
}

// ResolveLogicalModelForUserExcluding 按用户分组解析逻辑模型并排除已试线路。
func (svc Service) ResolveLogicalModelForUserExcluding(userID, logicalModelID string, intent channelssvc.ModelRequestIntent, excludeRouteIDs []string) (*channelssvc.RoutedModel, error) {
	access, err := svc.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	return svc.ResolveLogicalModelExcluding(access, logicalModelID, intent, excludeRouteIDs)
}

// RecordLogicalRouteUpstreamFailure 记录逻辑模型线路的上游明确错误（401/403/404/429）以触发分布式熔断。
func (svc Service) RecordLogicalRouteUpstreamFailure(ctx context.Context, channelID, channelModelID string, statusCode int, retryAfter time.Duration) {
	if svc.breaker == nil {
		return
	}
	svc.breaker.RecordUpstreamFailure(ctx, channelID, channelModelID, statusCode, retryAfter)
}

func validateLogicalTaskDraftMetadata(input map[string]any) error {
	if input == nil {
		return nil
	}
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		return nil
	}
	if err := channelssvc.ValidateVideoProviderOptions(metadata); err != nil {
		return err
	}
	if _, err := channelssvc.ParseVideoDraftMetadata(metadata); err != nil {
		return err
	}
	return nil
}

// ResolveLogicalModelTaskSelectionExcluding 解析逻辑模型路由（排除已试线路）并写回任务输入。
// 传入事务 store 时全程绑定该事务查询，严禁绕回外层连接池。
func (svc Service) ResolveLogicalModelTaskSelectionExcluding(store *gorm.DB, userID, logicalModelID string, input map[string]any, taskType, operation string, excludeRouteIDs []string) (map[string]any, *channelssvc.RoutedModel, error) {
	bound := svc.withStore(store)
	if input == nil {
		input = map[string]any{}
	}
	if err := validateLogicalTaskDraftMetadata(input); err != nil {
		return input, nil, err
	}
	intent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, operation)
	routed, err := bound.ResolveLogicalModelForUserExcluding(userID, logicalModelID, intent, excludeRouteIDs)
	if err != nil {
		return input, nil, err
	}
	if routed == nil {
		return input, nil, kernel.BadRequest("所选模型不可用")
	}
	if channelssvc.NormalizeCapability(routed.Intent.Capability) == "image" && routed.Intent.Options != nil {
		input["capabilityOptions"] = maps.Clone(routed.Intent.Options)
	}
	return bound.ApplyRoutedProviderSelection(input, routed), routed, nil
}

// ApplyRoutedProviderSelection 将逻辑模型路由结果写回任务输入 config。
func (svc Service) ApplyRoutedProviderSelection(input map[string]any, routed *channelssvc.RoutedModel) map[string]any {
	return applyRoutedProviderSelection(input, routed)
}

// ResolveLogicalModelTaskSelection 解析逻辑模型路由并写回任务输入；图片能力同步 capabilityOptions。
// 当 requiredRouteID 非空时仅允许命中该指定线路（如视频样片升成片锁定原路由），禁止落到其他备用线路。
// 传入事务 store 时全程绑定该事务查询，严禁绕回外层连接池。
func (svc Service) ResolveLogicalModelTaskSelection(store *gorm.DB, userID, logicalModelID string, input map[string]any, taskType, operation, requiredRouteID string) (map[string]any, *channelssvc.RoutedModel, error) {
	bound := svc.withStore(store)
	if input == nil {
		input = map[string]any{}
	}
	if err := validateLogicalTaskDraftMetadata(input); err != nil {
		return input, nil, err
	}
	intent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, operation)
	requiredRouteID = strings.TrimSpace(requiredRouteID)
	var (
		routed *channelssvc.RoutedModel
		err    error
	)
	if requiredRouteID != "" {
		access, accessErr := bound.userGroupAccess(userID)
		if accessErr != nil {
			return input, nil, accessErr
		}
		routed, err = bound.resolveLogicalModel(access, logicalModelID, intent, requiredRouteID, nil)
	} else {
		routed, err = bound.ResolveLogicalModelForUser(userID, logicalModelID, intent)
	}
	if err != nil {
		return input, nil, err
	}
	if routed == nil {
		return input, nil, kernel.BadRequest("所选模型不可用")
	}
	if channelssvc.NormalizeCapability(routed.Intent.Capability) == "image" && routed.Intent.Options != nil {
		input["capabilityOptions"] = maps.Clone(routed.Intent.Options)
	}
	resolved := bound.ApplyRoutedProviderSelection(input, routed)
	return resolved, routed, nil
}

// NormalizeCapabilityConfigForSave 导出能力合同保存前规范化入口。
func (svc Service) NormalizeCapabilityConfigForSave(capability, protocolID, modelName string, raw []byte) ([]byte, error) {
	return svc.normalizeCapabilityConfigForSave(capability, protocolID, modelName, raw)
}
