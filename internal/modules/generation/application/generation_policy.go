package application

import (
	"context"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/kernel"
)

func requireGenerationAdminActor(actor Actor) error {
	if actor.ID == "" {
		return kernel.Unauthorized("未登录")
	}
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// LoadGenerationPolicyFromStore 在启动时从 generation_policies 表加载策略并预热无锁内存快照。
func (svc Service) LoadGenerationPolicyFromStore(ctx context.Context) error {
	if svc.policyHolder == nil || svc.store == nil {
		return nil
	}
	return svc.policyHolder.LoadFromStore(ctx, svc.store)
}

// RunGenerationPolicySync 托管订阅 Redis Pub/Sub，实现多副本生成前置策略热刷新。
func (svc Service) RunGenerationPolicySync(ctx context.Context) error {
	if svc.policyHolder == nil || svc.store == nil {
		return nil
	}
	return svc.policyHolder.RunSyncSubscriber(ctx, svc.store)
}

// AdminGetGenerationPolicy 返回脱敏后的生成前置策略（强制管理员权限校验）。
func (svc Service) AdminGetGenerationPolicy(ctx context.Context, actor Actor) (generationdto.GenerationPolicySetting, error) {
	if err := requireGenerationAdminActor(actor); err != nil {
		return generationdto.GenerationPolicySetting{}, err
	}
	if svc.store != nil && svc.policyHolder != nil {
		if err := svc.policyHolder.LoadFromStore(ctx, svc.store); err != nil {
			return generationdto.GenerationPolicySetting{}, err
		}
	}
	return svc.policyHolder.Snapshot().Public, nil
}

// AdminSaveGenerationPolicy 校验、加密、持久化生成前置策略并同事务写 TargetTypeGatewayPolicy 审计，同步刷新全集群快照。
func (svc Service) AdminSaveGenerationPolicy(ctx context.Context, actor Actor, input generationdto.GenerationPolicySetting) (generationdto.GenerationPolicySetting, error) {
	if err := requireGenerationAdminActor(actor); err != nil {
		return generationdto.GenerationPolicySetting{}, err
	}
	return svc.policyHolder.SavePolicy(ctx, svc.store, actor.ID, input)
}
