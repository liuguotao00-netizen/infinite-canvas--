package httpx

import "context"

type bridgeIdentityContextKey struct{}

// WithBridgeIdentity 将经桥接鉴权中间件验证过的身份写入请求上下文。
func WithBridgeIdentity(ctx context.Context, identity any) context.Context {
	return context.WithValue(ctx, bridgeIdentityContextKey{}, identity)
}

// BridgeIdentity 读取桥接鉴权中间件写入的已验证身份。
func BridgeIdentity(ctx context.Context) (any, bool) {
	if ctx == nil {
		return nil, false
	}
	identity, ok := ctx.Value(bridgeIdentityContextKey{}).(any)
	return identity, ok && identity != nil
}
