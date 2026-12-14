package service

import (
	"context"

	"mfncanvas/internal/generation"
)

// ContextWithProtocolRegistry attaches the live plugin-runtime protocol registry to ctx.
func ContextWithProtocolRegistry(ctx context.Context) (context.Context, error) {
	registry, err := ProtocolRegistry()
	if err != nil {
		return ctx, err
	}
	return generation.WithProtocolRegistry(ctx, registry), nil
}