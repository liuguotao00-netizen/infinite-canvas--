package application

import (
	"context"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// LoadRoutePolicyFromStore 从数据库加载已持久化的渠道路由策略并刷新共享 RoutePolicyHolder 热快照。
func (svc Service) LoadRoutePolicyFromStore(ctx context.Context) error {
	if svc.store == nil || svc.deps.PolicyHolder == nil {
		return nil
	}
	return svc.deps.PolicyHolder.LoadFromStore(ctx, svc.store)
}

// RunRoutePolicySync 订阅 Redis Pub/Sub 通道，在集群其他副本保存策略或巡检更新后实时重载本机快照。
func (svc Service) RunRoutePolicySync(ctx context.Context) error {
	if svc.store == nil || svc.deps.PolicyHolder == nil {
		return nil
	}
	return svc.deps.PolicyHolder.RunSyncSubscriber(ctx, svc.store)
}

// readRoutePolicyFromStore 内部读取最新路由策略（供后台巡检与管理端接口复用）。
func (svc Service) readRoutePolicyFromStore(ctx context.Context) (channelsdto.RoutePolicy, error) {
	if svc.store == nil {
		if svc.deps.PolicyHolder != nil {
			return svc.deps.PolicyHolder.Policy(), nil
		}
		return channelssvc.DefaultRoutePolicy(), nil
	}
	record, found, err := channelsrepository.NewStore(svc.store).GetRoutePolicy(ctx)
	if err != nil {
		return channelsdto.RoutePolicy{}, err
	}
	if !found {
		return channelssvc.DefaultRoutePolicy(), nil
	}
	parsed, err := channelssvc.DecodeStoredRoutePolicy(record.PolicyJSON)
	if err != nil {
		return channelsdto.RoutePolicy{}, err
	}
	parsed.UpdatedBy = record.UpdatedBy
	parsed.LastMonitorRunAt = record.LastMonitorRunAt
	if !record.UpdatedAt.IsZero() {
		updatedAt := record.UpdatedAt
		parsed.UpdatedAt = &updatedAt
	}
	return parsed, nil
}

// AdminGetRoutePolicy 读取当前生效的渠道路由亲和与熔断容错策略（管理端只读，强制管理员权限）。
func (svc Service) AdminGetRoutePolicy(ctx context.Context, actor Actor) (channelsdto.RoutePolicy, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelsdto.RoutePolicy{}, err
	}
	return svc.readRoutePolicyFromStore(ctx)
}

// AdminSaveRoutePolicy 校验并持久化渠道路由亲和与熔断策略，记录 TargetTypeGatewayPolicy 审计并广播集群刷新热快照。
func (svc Service) AdminSaveRoutePolicy(ctx context.Context, actor Actor, input channelsdto.RoutePolicy) (channelsdto.RoutePolicy, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelsdto.RoutePolicy{}, err
	}
	return svc.deps.PolicyHolder.SavePolicy(ctx, svc.store, actor.ID, input, svc.deps.AppendAudit)
}
