// RoutePolicyHolder 维护渠道路由亲和、容错熔断与巡检策略的无锁编译快照（atomic.Pointer）及 Redis 多副本热同步：
//   - 热路径（熔断判定、亲和配置、最大切线次数）O(1) 无锁直读，与 RouteCircuitBreaker 解耦；
//   - 保存路径在单事务内完成持久化并写入 audit.TargetTypeGatewayPolicy 审计，提交后原子更新本机快照并广播集群；
//   - 巡检时间戳回写后同步更新内存快照并广播集群，消除多副本重启前时间戳滞后。

package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

const routePolicyRedisChannel = "channels:route_policy:changed"

// RoutePolicyHolder 是进程级共享的渠道路由、熔断与巡检策略持有者。
type RoutePolicyHolder struct {
	current atomic.Pointer[CompiledRoutePolicy]
	redis   *platformredis.Manager
}

// NewRoutePolicyHolder 创建渠道路由策略持有者并预置默认编译快照。
func NewRoutePolicyHolder(redisManager *platformredis.Manager) *RoutePolicyHolder {
	holder := &RoutePolicyHolder{redis: redisManager}
	holder.current.Store(CompileRoutePolicy(DefaultRoutePolicy()))
	return holder
}

// Snapshot 无锁返回当前生效的只读编译策略快照。
func (h *RoutePolicyHolder) Snapshot() *CompiledRoutePolicy {
	if h == nil {
		return CompileRoutePolicy(DefaultRoutePolicy())
	}
	if compiled := h.current.Load(); compiled != nil {
		return compiled
	}
	fallback := CompileRoutePolicy(DefaultRoutePolicy())
	h.current.Store(fallback)
	return fallback
}

// Policy 返回当前生效的策略值副本。
func (h *RoutePolicyHolder) Policy() channelsdto.RoutePolicy {
	return h.Snapshot().Policy
}

// SetPolicy 原子刷新当前生效的编译策略快照（供单测及热重载使用）。
func (h *RoutePolicyHolder) SetPolicy(policy channelsdto.RoutePolicy) {
	if h == nil {
		return
	}
	h.current.Store(CompileRoutePolicy(policy))
}

// MaxFailoverAttempts 返回当前策略配置的无感切线最大尝试次数（1..5）。
func (h *RoutePolicyHolder) MaxFailoverAttempts() int {
	attempts := h.Snapshot().Policy.MaxFailoverAttempts
	if attempts < minFailoverAttempts {
		return defaultMaxFailoverAttempts
	}
	if attempts > maxFailoverAttempts {
		return maxFailoverAttempts
	}
	return attempts
}

// LoadFromStore 从 PostgreSQL channel_route_policies 表加载策略并刷新内存热快照；行不存在时回置默认策略。
func (h *RoutePolicyHolder) LoadFromStore(ctx context.Context, db *gorm.DB) error {
	if h == nil || db == nil {
		return nil
	}
	record, found, err := channelsrepository.NewStore(db).GetRoutePolicy(ctx)
	if err != nil {
		return err
	}
	if !found {
		h.SetPolicy(DefaultRoutePolicy())
		return nil
	}
	parsed, err := DecodeStoredRoutePolicy(record.PolicyJSON)
	if err != nil {
		return err
	}
	parsed.UpdatedBy = record.UpdatedBy
	parsed.LastMonitorRunAt = record.LastMonitorRunAt
	if !record.UpdatedAt.IsZero() {
		updatedAt := record.UpdatedAt
		parsed.UpdatedAt = &updatedAt
	}
	h.SetPolicy(parsed)
	return nil
}

// SavePolicy 校验并持久化渠道路由、熔断与巡检策略，在同事务中写入 TargetTypeGatewayPolicy 审计，
// 提交后原子刷新本机快照并通过 Redis Pub/Sub 广播集群其他副本。
func (h *RoutePolicyHolder) SavePolicy(
	ctx context.Context,
	db *gorm.DB,
	actorID string,
	input channelsdto.RoutePolicy,
	appendAudit func(tx *gorm.DB, actorID, action, targetType, targetID, summary string, metadata map[string]any) error,
) (channelsdto.RoutePolicy, error) {
	if db == nil {
		return channelsdto.RoutePolicy{}, kernel.NewAppError(500, "数据库连接未初始化")
	}
	normalized, err := NormalizeRoutePolicy(input)
	if err != nil {
		return channelsdto.RoutePolicy{}, err
	}
	now := time.Now().UTC()
	payload := normalized
	payload.UpdatedBy = ""
	payload.UpdatedAt = nil
	payload.LastMonitorRunAt = nil
	raw, err := json.Marshal(payload)
	if err != nil {
		return channelsdto.RoutePolicy{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var saved channelsdto.RoutePolicy
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := channelsrepository.NewStore(tx)
		// 先对全局策略行加排他行锁（行不存在时幂等落库），避免并发保存与巡检时间戳回写交叉覆盖。
		if _, _, lockErr := repo.GetRoutePolicyForUpdate(ctx); lockErr != nil {
			return lockErr
		}
		if saveErr := repo.SaveRoutePolicy(ctx, string(raw), actorID, now); saveErr != nil {
			return saveErr
		}
		record, found, getErr := repo.GetRoutePolicy(ctx)
		if getErr != nil {
			return getErr
		}
		saved = normalized
		saved.UpdatedBy = strings.TrimSpace(actorID)
		saved.UpdatedAt = &now
		if found {
			saved.LastMonitorRunAt = record.LastMonitorRunAt
		}
		auditMeta := map[string]any{
			"affinityEnabled":     normalized.AffinityEnabled,
			"affinityTtlSeconds":  normalized.AffinityTTLSeconds,
			"maxFailoverAttempts": normalized.MaxFailoverAttempts,
			"statusCodeRules":     len(normalized.StatusCodeRules),
			"keywordCircuit":      normalized.KeywordCircuitEnabled,
			"keywordCount":        len(normalized.BlockedErrorKeywords),
		}
		if appendAudit != nil {
			return appendAudit(
				tx,
				actorID,
				"channels.route_policy.save",
				string(audit.TargetTypeGatewayPolicy),
				channelsrepository.DefaultRoutePolicyRowID,
				"更新渠道路由亲和与容错熔断策略",
				auditMeta,
			)
		}
		return audit.AppendAdminAudit(
			tx,
			actorID,
			"channels.route_policy.save",
			string(audit.TargetTypeGatewayPolicy),
			channelsrepository.DefaultRoutePolicyRowID,
			"更新渠道路由亲和与容错熔断策略",
			auditMeta,
		)
	}); err != nil {
		return channelsdto.RoutePolicy{}, err
	}

	if h != nil {
		// 提交后统一回读数据库刷新内存快照，杜绝并发提交时以旧本地快照覆盖最新持久化状态。
		loadCtx, cancel := detachSideEffectContext(ctx, routeSideEffectRedisTimeout)
		loadErr := h.LoadFromStore(loadCtx, db)
		cancel()
		if loadErr != nil {
			slog.Warn("reload channel route policy after save failed", "err", loadErr)
			h.SetPolicy(saved)
		}
		h.publishChanged(ctx)
	}
	return saved, nil
}

// TouchMonitorTimestamp 原子回写巡检时间戳并从数据库重读刷新本机内存快照与集群广播，
// 避免用内存中旧策略快照覆盖并发刚提交的策略修改。
func (h *RoutePolicyHolder) TouchMonitorTimestamp(ctx context.Context, db *gorm.DB, monitorRunAt *time.Time) error {
	if db == nil || monitorRunAt == nil {
		return nil
	}
	defaultRaw, _ := json.Marshal(DefaultRoutePolicy())
	if err := channelsrepository.NewStore(db).TouchMonitorRunTimestamp(ctx, monitorRunAt, string(defaultRaw)); err != nil {
		return err
	}
	if h != nil {
		loadCtx, cancel := detachSideEffectContext(ctx, routeSideEffectRedisTimeout)
		loadErr := h.LoadFromStore(loadCtx, db)
		cancel()
		if loadErr != nil {
			slog.Warn("reload channel route policy after monitor timestamp update failed", "err", loadErr)
		}
		h.publishChanged(ctx)
	}
	return nil
}

// RunSyncSubscriber 订阅 Redis Pub/Sub channels:route_policy:changed 实现多副本热同步。
func (h *RoutePolicyHolder) RunSyncSubscriber(ctx context.Context, db *gorm.DB) error {
	if h == nil || h.redis == nil || db == nil {
		return nil
	}
	channelName := platformredis.Key(routePolicyRedisChannel)
	for ctx.Err() == nil {
		client, err := h.redis.Client()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(3 * time.Second):
				continue
			}
		}
		pubsub := client.Subscribe(ctx, channelName)
		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case _, ok := <-ch:
				if !ok {
					_ = pubsub.Close()
					goto reconnect
				}
				if loadErr := h.LoadFromStore(ctx, db); loadErr != nil {
					slog.Warn("reload channel route policy on pubsub event failed", "err", loadErr)
				}
			}
		}
	reconnect:
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	return nil
}

func (h *RoutePolicyHolder) publishChanged(ctx context.Context) {
	if h == nil || h.redis == nil {
		return
	}
	client, err := h.redis.Client()
	if err != nil {
		return
	}
	pubCtx, cancel := detachSideEffectContext(ctx, routeSideEffectRedisTimeout)
	defer cancel()
	if err := client.Publish(pubCtx, platformredis.Key(routePolicyRedisChannel), time.Now().UTC().Format(time.RFC3339Nano)).Err(); err != nil {
		slog.Warn("publish channel route policy changed event failed", "err", err)
	}
}
