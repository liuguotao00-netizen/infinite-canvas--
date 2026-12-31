package application

import (
	"context"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/kernel"
)

// AdminLookupReferencePricing 根据能力与模型标识查询官方基准参考成本价（models.dev + 内置多模态 SKU 目录）。
func (svc Service) AdminLookupReferencePricing(ctx context.Context, actor Actor, query channelsdto.ReferencePricingQuery) (*channelsdto.ReferencePricingResult, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	if svc.deps.ReferencePricing == nil {
		return nil, kernel.NewAppError(500, "参考定价目录尚未初始化")
	}
	return svc.deps.ReferencePricing.Lookup(ctx, query)
}
