package service

import (
	"context"

	"mfncanvas/internal/generation"
)

// ContextWithProtocolRegistry attaches the live plugin-runtime protocol registry to ctx.
func ContextWithProtocolRegistry(ctx context.Context) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := generation.ProtocolRegistryFromContext(ctx); ok {
		return ctx, nil
	}
	registry, err := ProtocolRegistry()
	if err != nil {
		return ctx, err
	}
	return generation.WithProtocolRegistry(ctx, registry), nil
}
