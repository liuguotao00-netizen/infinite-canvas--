package kernel

import (
	"context"
	"time"
)

// ShortBackgroundTimeout 是底层短操作（缓存刷新、队列入队、DNS 探测等）的默认上限。
const ShortBackgroundTimeout = 5 * time.Second

// BoundedContext 返回带明确超时的有界后台上下文，仅用于调用链无法传递请求/worker ctx 的短操作。
// 使用方必须 defer cancel()，并在注释中说明为什么无法继承上游 ctx。
func BoundedContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = ShortBackgroundTimeout
	}
	return context.WithTimeout(context.Background(), timeout)
}

// BoundedContextDeadline 返回以指定截止时间约束的有界后台上下文，供关停/视频任务等需要 absolute deadline 的短操作使用。
func BoundedContextDeadline(deadline time.Time) (context.Context, context.CancelFunc) {
	if deadline.IsZero() {
		return BoundedContext(ShortBackgroundTimeout)
	}
	return context.WithDeadline(context.Background(), deadline)
}

// EnsureContext 为仅承载 context.WithValue 等内存语义的辅助函数补一个非 nil 根上下文。
// 它不执行 I/O；真实网络/数据库/对象存储操作必须使用请求/worker ctx 或有界后台上下文。
func EnsureContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// RootContext 返回进程级生命周期根上下文，仅供 bootstrap 生命周期与关停链路使用。
func RootContext() context.Context {
	return context.Background()
}
