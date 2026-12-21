package application

import (
	"context"
	"errors"
	"mfncanvas/internal/platform/kernel"

	channelsvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
)

// ProtocolRegistryForGeneration 返回当前插件运行时协议注册表。
func (svc Service) ProtocolRegistryForGeneration() (*protocol.Registry, error) {
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return nil, errors.New("协议注册表不可用")
	}
	return svc.deps.Runtime.ProtocolRegistry()
}

// ContextWithProtocolRegistry 把当前协议注册表写入 ctx；ctx 已有注册表时保持原样。
func (svc Service) ContextWithProtocolRegistry(ctx context.Context) (context.Context, error) {
	ctx = kernel.EnsureContext(ctx)
	if _, ok := channelsvc.ProtocolRegistryFromContext(ctx); ok {
		return ctx, nil
	}
	registry, err := svc.ProtocolRegistryForGeneration()
	if err != nil {
		return ctx, err
	}
	return channelsvc.WithProtocolRegistry(ctx, registry), nil
}
