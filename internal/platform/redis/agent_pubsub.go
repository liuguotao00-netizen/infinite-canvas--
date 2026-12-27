package redis

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

const (
	agentPubSubReconnectDelay = time.Second
	agentDeltaOpTimeout       = 3 * time.Second
)

// AgentRunPubSub 基于平台 Redis Pub/Sub 实现跨实例 Agent Run 检查点唤醒与临时流式增量直推。
//   - 检查点唤醒通道（<prefix>:agent:run:events）：仅广播 runID，由消费端按 seq 游标读取 PG 权威事件；
//   - 临时增量通道（<prefix>:agent:run:delta:<runID>）：全进程共享单条 *redis.PubSub 连接，
//     按本实例活跃 SSE 订阅的 runID 引用计数动态精确 Subscribe/Unsubscribe，彻底消除 PSubscribe(delta:*) 扇出风暴。
type AgentRunPubSub struct {
	redis        *Manager
	eventChannel string
	deltaPrefix  string
	logger       *slog.Logger

	deltaMu     sync.Mutex
	deltaRefs   map[string]int
	deltaNotify chan struct{}
}

// NewAgentRunPubSub 创建跨实例 Agent Run 事件与流式增量 Pub/Sub 适配器。
func NewAgentRunPubSub(redisManager *Manager, logger *slog.Logger) *AgentRunPubSub {
	deltaPrefix := Key("agent", "run", "delta") + ":"
	return &AgentRunPubSub{
		redis:        redisManager,
		eventChannel: Key("agent", "run", "events"),
		deltaPrefix:  deltaPrefix,
		logger:       logger,
		deltaRefs:    make(map[string]int),
		deltaNotify:  make(chan struct{}, 1),
	}
}

func (p *AgentRunPubSub) deltaChannel(runID string) string {
	return p.deltaPrefix + runID
}

func (p *AgentRunPubSub) signalDeltaSync() {
	if p == nil || p.deltaNotify == nil {
		return
	}
	select {
	case p.deltaNotify <- struct{}{}:
	default:
	}
}

// WatchDeltaRun 增加指定 runID 的跨实例临时增量订阅引用计数；从 0->1 时通知共享 PubSub 精确 Subscribe。
func (p *AgentRunPubSub) WatchDeltaRun(runID string) {
	if p == nil {
		return
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return
	}
	p.deltaMu.Lock()
	if p.deltaRefs == nil {
		p.deltaRefs = make(map[string]int)
	}
	p.deltaRefs[runID]++
	becameActive := p.deltaRefs[runID] == 1
	p.deltaMu.Unlock()
	if becameActive {
		p.signalDeltaSync()
	}
}

// UnwatchDeltaRun 减少指定 runID 的跨实例临时增量订阅引用计数；从 1->0 时通知共享 PubSub 精确 Unsubscribe。
func (p *AgentRunPubSub) UnwatchDeltaRun(runID string) {
	if p == nil {
		return
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return
	}
	p.deltaMu.Lock()
	becameInactive := false
	if count := p.deltaRefs[runID]; count <= 1 {
		if count == 1 {
			delete(p.deltaRefs, runID)
			becameInactive = true
		}
	} else {
		p.deltaRefs[runID] = count - 1
	}
	p.deltaMu.Unlock()
	if becameInactive {
		p.signalDeltaSync()
	}
}

func (p *AgentRunPubSub) snapshotDeltaRuns() map[string]struct{} {
	p.deltaMu.Lock()
	defer p.deltaMu.Unlock()
	out := make(map[string]struct{}, len(p.deltaRefs))
	for runID, count := range p.deltaRefs {
		if count > 0 {
			out[runID] = struct{}{}
		}
	}
	return out
}

// Publish 向跨实例检查点通道广播有新持久化事件的 runID；发布失败仅记告警，由 SSE 兜底轮询补齐。
func (p *AgentRunPubSub) Publish(ctx context.Context, runID string) error {
	if p == nil || p.redis == nil {
		return nil
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil
	}
	client, err := p.redis.Client()
	if err != nil {
		p.warn("agent event pubsub client unavailable", "run_id", runID, "error", err)
		return err
	}
	if err := client.Publish(ctx, p.eventChannel, runID).Err(); err != nil {
		p.warn("agent event pubsub publish failed", "run_id", runID, "error", err)
		return err
	}
	return nil
}

// Subscribe 持续订阅跨实例检查点频道并回调本地唤醒；断线自动退避重连，ctx 取消后退出。
func (p *AgentRunPubSub) Subscribe(ctx context.Context, onRunID func(runID string)) error {
	if p == nil || p.redis == nil || onRunID == nil {
		<-ctx.Done()
		return nil
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		client, err := p.redis.Client()
		if err != nil {
			p.warn("agent event pubsub subscribe client unavailable", "error", err)
			if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
				return nil
			}
			continue
		}
		pubsub := client.Subscribe(ctx, p.eventChannel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			p.warn("agent event pubsub subscribe failed", "channel", p.eventChannel, "error", err)
			if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
				return nil
			}
			continue
		}
		ch := pubsub.Channel()
		disconnected := false
		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case msg, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				if msg == nil {
					continue
				}
				if runID := strings.TrimSpace(msg.Payload); runID != "" {
					onRunID(runID)
				}
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		p.warn("agent event pubsub channel closed; reconnecting", "channel", p.eventChannel)
		if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
			return nil
		}
	}
}

// PublishDelta 向 <prefix>:agent:run:delta:<runID> 发布单帧临时流式增量载荷。
func (p *AgentRunPubSub) PublishDelta(ctx context.Context, runID string, payload []byte) error {
	if p == nil || p.redis == nil || len(payload) == 0 {
		return nil
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil
	}
	client, err := p.redis.Client()
	if err != nil {
		p.warn("agent delta pubsub client unavailable", "run_id", runID, "error", err)
		return err
	}
	channel := p.deltaChannel(runID)
	if err := client.Publish(ctx, channel, payload).Err(); err != nil {
		p.warn("agent delta pubsub publish failed", "run_id", runID, "error", err)
		return err
	}
	return nil
}

func (p *AgentRunPubSub) syncDeltaSubscriptions(ctx context.Context, pubsub *goredis.PubSub, subscribed map[string]struct{}) error {
	desired := p.snapshotDeltaRuns()
	var addRuns []string
	var addChannels []string
	for runID := range desired {
		if _, ok := subscribed[runID]; !ok {
			addRuns = append(addRuns, runID)
			addChannels = append(addChannels, p.deltaChannel(runID))
		}
	}
	var removeRuns []string
	var removeChannels []string
	for runID := range subscribed {
		if _, ok := desired[runID]; !ok {
			removeRuns = append(removeRuns, runID)
			removeChannels = append(removeChannels, p.deltaChannel(runID))
		}
	}
	if len(addChannels) > 0 {
		opCtx, cancel := context.WithTimeout(ctx, agentDeltaOpTimeout)
		err := pubsub.Subscribe(opCtx, addChannels...)
		cancel()
		if err != nil {
			return err
		}
		for _, runID := range addRuns {
			subscribed[runID] = struct{}{}
		}
	}
	if len(removeChannels) > 0 {
		opCtx, cancel := context.WithTimeout(ctx, agentDeltaOpTimeout)
		err := pubsub.Unsubscribe(opCtx, removeChannels...)
		cancel()
		if err != nil {
			return err
		}
		for _, runID := range removeRuns {
			delete(subscribed, runID)
		}
	}
	return nil
}

// SubscribeDelta 在全进程共享的单一 *redis.PubSub 连接上按活跃 runID 精确订阅 <prefix>:agent:run:delta:<runID>；
// 不再使用通配 PSubscribe，断线后自动退避重连并恢复当前活跃 runID 集合，ctx 取消后退出。
func (p *AgentRunPubSub) SubscribeDelta(ctx context.Context, onDelta func(runID string, payload []byte)) error {
	if p == nil || p.redis == nil || onDelta == nil {
		<-ctx.Done()
		return nil
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		client, err := p.redis.Client()
		if err != nil {
			p.warn("agent delta pubsub subscribe client unavailable", "error", err)
			if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
				return nil
			}
			continue
		}
		initialRuns := p.snapshotDeltaRuns()
		initialChannels := make([]string, 0, len(initialRuns))
		for runID := range initialRuns {
			initialChannels = append(initialChannels, p.deltaChannel(runID))
		}
		pubsub := client.Subscribe(ctx, initialChannels...)
		if len(initialChannels) > 0 {
			if _, err := pubsub.Receive(ctx); err != nil {
				_ = pubsub.Close()
				if ctx.Err() != nil {
					return nil
				}
				p.warn("agent delta pubsub subscribe failed", "count", len(initialChannels), "error", err)
				if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
					return nil
				}
				continue
			}
		} else {
			pingCtx, cancel := context.WithTimeout(ctx, agentDeltaOpTimeout)
			pingErr := pubsub.Ping(pingCtx)
			if pingErr == nil {
				_, pingErr = pubsub.Receive(pingCtx)
			}
			cancel()
			if pingErr != nil {
				_ = pubsub.Close()
				if ctx.Err() != nil {
					return nil
				}
				p.warn("agent delta pubsub ping failed", "error", pingErr)
				if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
					return nil
				}
				continue
			}
		}

		subscribed := initialRuns
		ch := pubsub.Channel()
		disconnected := false
		// 捕捉建连窗口期间并发到达的 WatchDeltaRun / UnwatchDeltaRun。
		if err := p.syncDeltaSubscriptions(ctx, pubsub, subscribed); err != nil {
			if ctx.Err() != nil {
				_ = pubsub.Close()
				return nil
			}
			p.warn("agent delta pubsub initial sync failed", "error", err)
			disconnected = true
		}

		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case <-p.deltaNotify:
				if err := p.syncDeltaSubscriptions(ctx, pubsub, subscribed); err != nil {
					if ctx.Err() != nil {
						_ = pubsub.Close()
						return nil
					}
					p.warn("agent delta pubsub sync failed; reconnecting", "error", err)
					disconnected = true
				}
			case msg, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				if msg == nil || len(msg.Payload) == 0 {
					continue
				}
				runID := strings.TrimPrefix(msg.Channel, p.deltaPrefix)
				if strings.TrimSpace(runID) != "" {
					onDelta(runID, []byte(msg.Payload))
				}
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		p.warn("agent delta pubsub channel closed; reconnecting")
		if !waitAgentPubSubReconnect(ctx, agentPubSubReconnectDelay) {
			return nil
		}
	}
}

func (p *AgentRunPubSub) warn(msg string, args ...any) {
	if p.logger != nil {
		p.logger.Warn(msg, args...)
	}
}

func waitAgentPubSubReconnect(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
