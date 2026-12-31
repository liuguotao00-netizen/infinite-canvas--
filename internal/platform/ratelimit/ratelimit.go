// Package ratelimit 提供基于 Redis（redis_rate/v10 GCRA）的分布式请求限流中间件。
// 当未注入 Redis（如单元测试环境）时优雅透传；Redis 故障时生产默认 fail-closed（返回 503），
// 非生产或显式配置降级时记录告警并放行。超限统一返回标准 HTTP 429 JSON 错误信封与 Retry-After 头。
package ratelimit

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis_rate/v10"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

const redisCheckTimeout = 2 * time.Second

// Dimension 表示限流桶的统计维度：按客户端 IP 或已认证用户 ID。
type Dimension string

const (
	// DimensionIP 按可信代理还原后的客户端 IP 限流。
	DimensionIP Dimension = "ip"
	// DimensionUser 按已认证用户 ID 限流；上下文中无用户 ID 时回退到客户端 IP。
	DimensionUser Dimension = "user"
	// DimensionUserIP 按已认证用户 ID + 客户端 IP 复合维度限流；缺失用户 ID 时回退到客户端 IP。
	DimensionUserIP Dimension = "user_ip"
)

// Rule 定义一条路由档位限流规则。
type Rule struct {
	Name      string
	Dimension Dimension
	Limit     redis_rate.Limit
}

// Options 配置 Limiter 的日志、故障策略与用户 ID 提取回调。
// 通过回调函数注入用户 ID 提取，避免 platform 层反向依赖上层业务或 shared 包。
type Options struct {
	Logger            *slog.Logger
	FailClosed        *bool
	UserIDFromContext func(context.Context) string
	// OnRejected 在请求触发 HTTP 429 限流拒绝时回调（参数为规则名），用于写入观测指标。
	OnRejected func(rule string)
}

// Limiter 是基于 Redis 的分布式限流器，可安全并发调用。
type Limiter struct {
	redis        *platformredis.Manager
	logger       *slog.Logger
	failClosed   bool
	userIDLookup func(context.Context) string
	onRejected   func(rule string)
}

// New 构造分布式限流器；redisManager 为 nil 时中间件自动透传，方便无 Redis 单测。
func New(redisManager *platformredis.Manager, opts Options) *Limiter {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	failClosed := config.IsProduction()
	if opts.FailClosed != nil {
		failClosed = *opts.FailClosed
	}
	return &Limiter{
		redis:        redisManager,
		logger:       logger,
		failClosed:   failClosed,
		userIDLookup: opts.UserIDFromContext,
		onRejected:   opts.OnRejected,
	}
}

// Allow 直接在 Redis 上执行一次 GCRA 限流判定；returned skipped=true 表示未配置 Redis 而透传。
func (l *Limiter) Allow(ctx context.Context, rule Rule, dim Dimension, subject string) (redis_rate.Result, bool, error) {
	if l == nil || l.redis == nil || rule.Limit.Rate <= 0 || rule.Limit.Period <= 0 {
		return redis_rate.Result{}, true, nil
	}
	client, err := l.redis.Client()
	if err != nil {
		return redis_rate.Result{}, false, err
	}
	checkCtx, cancel := boundedContext(ctx, redisCheckTimeout)
	defer cancel()
	key := platformredis.Key("ratelimit", sanitizeKeyPart(rule.Name), string(dim), sanitizeKeyPart(subject))
	res, err := redis_rate.NewLimiter(client).Allow(checkCtx, key, rule.Limit)
	if err != nil {
		return redis_rate.Result{}, false, err
	}
	if res == nil {
		return redis_rate.Result{}, false, nil
	}
	return *res, false, nil
}

// Middleware 返回绑定指定限流档位的 Gin 中间件。
// 对 DimensionUser 档位，必须挂载在认证中间件之后以便提取已认证用户 ID。
func (l *Limiter) Middleware(rule Rule) gin.HandlerFunc {
	if l == nil || l.redis == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		dim, subject := l.resolveSubject(c, rule.Dimension)
		res, skipped, err := l.Allow(c.Request.Context(), rule, dim, subject)
		if skipped {
			c.Next()
			return
		}
		if err != nil {
			l.logger.Warn("rate limit backend error",
				"rule", rule.Name,
				"dimension", string(dim),
				"fail_closed", l.failClosed,
				"err", err,
			)
			if l.failClosed {
				appErr := kernel.NewBusinessError(kernel.ReasonUnavailable, "限流服务暂不可用，请稍后重试")
				appErr.Retryable = true
				httpx.FailError(c.Writer, appErr)
				c.Abort()
				return
			}
			c.Next()
			return
		}
		c.Header("X-RateLimit-Limit", strconv.Itoa(rule.Limit.Rate))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(max(0, res.Remaining)))
		if res.Allowed == 0 {
			if l.onRejected != nil {
				l.onRejected(rule.Name)
			}
			retryAfter := int(math.Ceil(res.RetryAfter.Seconds()))
			if retryAfter < 1 {
				retryAfter = 1
			}
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			appErr := kernel.NewBusinessError(kernel.ReasonRateLimited, "请求过于频繁，请稍后再试")
			appErr.Retryable = true
			httpx.FailError(c.Writer, appErr)
			c.Abort()
			return
		}
		c.Next()
	}
}

func (l *Limiter) resolveSubject(c *gin.Context, requested Dimension) (Dimension, string) {
	ip := strings.TrimSpace(httpx.ClientIPFromRequest(c.Request))
	if ip == "" {
		ip = "unknown"
	}
	if requested == DimensionUserIP && l.userIDLookup != nil && c.Request != nil {
		if userID := strings.TrimSpace(l.userIDLookup(c.Request.Context())); userID != "" {
			return DimensionUserIP, sanitizeKeyPart(userID) + "|" + sanitizeKeyPart(ip)
		}
	}
	if requested == DimensionUser && l.userIDLookup != nil && c.Request != nil {
		if userID := strings.TrimSpace(l.userIDLookup(c.Request.Context())); userID != "" {
			return DimensionUser, userID
		}
	}
	return DimensionIP, ip
}

func boundedContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		return kernel.BoundedContext(timeout)
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= timeout {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func sanitizeKeyPart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "default"
	}
	return strings.ReplaceAll(value, ":", "_")
}
