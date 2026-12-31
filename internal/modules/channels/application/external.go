package application

import (
	"context"
	"log/slog"
	"maps"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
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

// RecordLogicalRouteUpstreamFailure 根据动态策略（报错正文关键词优先，其次状态码区间）触发分布式熔断。
func (svc Service) RecordLogicalRouteUpstreamFailure(ctx context.Context, channelID, channelModelID string, statusCode int, errorText string, retryAfter time.Duration) {
	svc.RecordLogicalRouteUpstreamFailureWithKey(ctx, channelID, channelModelID, "", statusCode, errorText, retryAfter)
}

const autoDisableChannelKeyTimeout = 5 * time.Second

// RecordLogicalRouteUpstreamFailureWithKey 结合单把 API Key 维度触发分布式熔断；
// 当策略开启 AutoDisableInvalidKey 且确认凭证失效/欠费停用时，同步将单把 Key 置为 auto_disabled 并刷新路由快照。
// 停用落库使用 context.WithoutCancel 脱离请求取消信号，避免客户端超时断连造成数据库漏写。
func (svc Service) RecordLogicalRouteUpstreamFailureWithKey(ctx context.Context, channelID, channelModelID, channelKeyID string, statusCode int, errorText string, retryAfter time.Duration) {
	if svc.deps.CircuitBreaker == nil {
		return
	}
	decision := svc.deps.CircuitBreaker.RecordUpstreamFailureWithKey(ctx, channelID, channelModelID, channelKeyID, statusCode, errorText, retryAfter)
	if decision.ShouldAutoDisableKey && strings.TrimSpace(channelKeyID) != "" && svc.store != nil {
		disableCtx, cancel := context.WithTimeout(context.WithoutCancel(kernel.EnsureContext(ctx)), autoDisableChannelKeyTimeout)
		defer cancel()
		changed, err := channelsrepository.NewStore(svc.store).AutoDisableChannelAPIKey(disableCtx, channelKeyID, decision.AutoDisableCode, decision.AutoDisableReason)
		if err != nil {
			slog.Warn("auto disable channel api key failed",
				"channelId", channelID,
				"channelModelId", channelModelID,
				"channelKeyId", channelKeyID,
				"code", decision.AutoDisableCode,
				"err", err,
			)
			return
		}
		if changed {
			if m := svc.metrics(); m != nil {
				m.IncChannelKeyEvent("auto_disabled")
			}
			svc.InvalidateCatalog()
		}
	}
}

// RecordLogicalRouteSuccess 在逻辑模型线路成功响应后记录或刷新会话级渠道亲和绑定。
// switched 表示本次成功是通过故障切线落在备用线路上的，仅在策略允许切线迁移时覆写粘性指向。
func (svc Service) RecordLogicalRouteSuccess(ctx context.Context, logicalModelID, affinityKey, routeID string, switched bool) {
	if svc.deps.RouteAffinity == nil || svc.deps.PolicyHolder == nil {
		return
	}
	logicalModelID = strings.TrimSpace(logicalModelID)
	affinityKey = strings.TrimSpace(affinityKey)
	routeID = strings.TrimSpace(routeID)
	if logicalModelID == "" || affinityKey == "" || routeID == "" {
		return
	}
	policy := svc.deps.PolicyHolder.Policy()
	if !policy.AffinityEnabled {
		return
	}
	if switched && !policy.AffinitySwitchOnSuccess {
		return
	}
	svc.deps.RouteAffinity.Bind(ctx, logicalModelID, affinityKey, routeID, time.Duration(policy.AffinityTTLSeconds)*time.Second)
}

// RecordChannelKeySuccess 在渠道单把 API Key 成功响应后绑定或刷新会话级 Key 亲和，最大化上游账号级 Prompt Cache 命中率。
func (svc Service) RecordChannelKeySuccess(ctx context.Context, channelID, affinityKey, keyID string, switched bool) {
	if svc.deps.RouteAffinity == nil || svc.deps.PolicyHolder == nil {
		return
	}
	channelID = strings.TrimSpace(channelID)
	affinityKey = strings.TrimSpace(affinityKey)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || affinityKey == "" || keyID == "" {
		return
	}
	policy := svc.deps.PolicyHolder.Policy()
	if !policy.AffinityEnabled {
		return
	}
	if switched && !policy.AffinitySwitchOnSuccess {
		return
	}
	svc.deps.RouteAffinity.BindKey(ctx, channelID, affinityKey, keyID, time.Duration(policy.AffinityTTLSeconds)*time.Second)
}

// MaxFailoverAttempts 返回当前生效的无感切线最大尝试次数（含首次尝试）。
func (svc Service) MaxFailoverAttempts() int {
	if svc.deps.PolicyHolder == nil {
		return channelssvc.DefaultRoutePolicy().MaxFailoverAttempts
	}
	return svc.deps.PolicyHolder.MaxFailoverAttempts()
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
