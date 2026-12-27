package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/observability"
)

var (
	ErrStaleLease = errors.New("agent run lease is stale or lost")
	ErrRunClosed  = errors.New("agent run is terminal")
)

// RunEventPubSub 定义跨实例 Run 事件广播端口，使 agent 模块不直接依赖底层 Redis 客户端。
type RunEventPubSub interface {
	Publish(ctx context.Context, runID string) error
	Subscribe(ctx context.Context, onRunID func(runID string)) error
}

// RunDeltaPubSub 定义跨实例临时流式增量（agent_delta）广播的可选扩展端口。
// 若 AttachRemote 注入的实现同时满足该接口，EventBroker 会按活跃 runID 通过 WatchDeltaRun / UnwatchDeltaRun
// 动态精确订阅对应频道，避免全集群通配订阅扇出风暴；
// 未实现时仍保证本实例零延迟直推及跨实例检查点（message_start/message_end）兜底收敛。
type RunDeltaPubSub interface {
	PublishDelta(ctx context.Context, runID string, payload []byte) error
	SubscribeDelta(ctx context.Context, onDelta func(runID string, payload []byte)) error
	WatchDeltaRun(runID string)
	UnwatchDeltaRun(runID string)
}

const (
	// 未接跨实例广播时的 SSE 兜底轮询周期（进程内通知已即时唤醒，1s 足够兜底）。
	eventPollIntervalLocal = time.Second
	// 接入跨实例 Pub/Sub 后的 SSE 兜底轮询周期（断线/丢消息兜底，显著降低数据库轮询压力）。
	eventPollIntervalDistributed = 5 * time.Second
	// 单 SSE 订阅者临时流式增量通道容量；慢消费非阻塞丢弃，由权威 message_end 检查点兜底对齐。
	deltaSubscriberBuffer = 64
	// 跨实例持久化通知队列上限（按 runID 合并去重），永不阻塞业务事务提交线程。
	maxPendingRemoteNotifies = 2048
	// 跨实例临时流式增量异步发送通道容量，满则非阻塞丢弃，绝不拖慢模型流式回调。
	remoteDeltaQueueBuffer = 512
	// 单次远端 Pub/Sub 发布超时。
	remotePublishTimeout = time.Second
)

// remoteDeltaEnvelope 为跨实例临时流广播信封，携带 originID 防止发送方实例自回环造成双倍增量。
type remoteDeltaEnvelope struct {
	OriginID string                  `json:"originId"`
	Delta    agentdto.EphemeralDelta `json:"delta"`
}

// EventBroker 负责 SSE 检查点加速通知与纯内存/PubSub 临时流式增量直推：
//   - 持久化检查点通知（Publish/Subscribe）：本地即时唤醒，跨实例经按 runID 去重的异步有界队列发送；
//   - 临时流式增量（PublishDelta/SubscribeDelta）：本地有界非阻塞直推，跨实例经有界异步通道广播；
//   - 所有远端发送与订阅循环均由 RunRemoteListener(ctx) 统一托管与优雅退出。
type EventBroker struct {
	originID string

	mu               sync.Mutex
	subscribers      map[string]map[chan struct{}]struct{}
	deltaSubscribers map[string]map[chan agentdto.EphemeralDelta]struct{}
	remote           RunEventPubSub

	pendingNotifySet   map[string]struct{}
	pendingNotifyQueue []string
	notifySignal       chan struct{}
	remoteDeltaCh      chan agentdto.EphemeralDelta
}

func NewEventBroker() *EventBroker {
	return &EventBroker{
		originID:         uuid.NewString(),
		subscribers:      map[string]map[chan struct{}]struct{}{},
		deltaSubscribers: map[string]map[chan agentdto.EphemeralDelta]struct{}{},
		pendingNotifySet: map[string]struct{}{},
		notifySignal:     make(chan struct{}, 1),
		remoteDeltaCh:    make(chan agentdto.EphemeralDelta, remoteDeltaQueueBuffer),
	}
}

// AttachRemote 绑定跨实例事件广播端口；需在启动后台监听前调用。
// 若本地已有活跃的临时增量订阅，绑定后在锁内同步注册对应 runID 的精确远端订阅。
func (b *EventBroker) AttachRemote(remote RunEventPubSub) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.remote = remote
	if deltaRemote, ok := remote.(RunDeltaPubSub); ok {
		for runID, subs := range b.deltaSubscribers {
			if len(subs) > 0 {
				deltaRemote.WatchDeltaRun(runID)
			}
		}
	}
}

// PollInterval 返回 SSE 兜底轮询间隔：接入跨实例广播后放宽至 5s，否则 1s。
func (b *EventBroker) PollInterval() time.Duration {
	if b == nil {
		return eventPollIntervalLocal
	}
	b.mu.Lock()
	hasRemote := b.remote != nil
	b.mu.Unlock()
	if hasRemote {
		return eventPollIntervalDistributed
	}
	return eventPollIntervalLocal
}

func (b *EventBroker) Subscribe(runID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	if b.subscribers[runID] == nil {
		b.subscribers[runID] = map[chan struct{}]struct{}{}
	}
	b.subscribers[runID][ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if set := b.subscribers[runID]; set != nil {
			delete(set, ch)
			if len(set) == 0 {
				delete(b.subscribers, runID)
			}
		}
		b.mu.Unlock()
	}
}

// SubscribeDelta 订阅指定 Run 的临时流式增量（event: agent_delta），带 64 帧有界非阻塞缓冲。
// 本地该 runID 的订阅计数 0->1 与 1->0 在同一把 b.mu 锁内调用远端 WatchDeltaRun / UnwatchDeltaRun，
// 彻底消除瞬断竞态导致的远端订阅引用计数单调泄漏或误退订。
func (b *EventBroker) SubscribeDelta(runID string) (<-chan agentdto.EphemeralDelta, func()) {
	ch := make(chan agentdto.EphemeralDelta, deltaSubscriberBuffer)
	if b == nil || runID == "" {
		return ch, func() {}
	}
	b.mu.Lock()
	if b.deltaSubscribers == nil {
		b.deltaSubscribers = map[string]map[chan agentdto.EphemeralDelta]struct{}{}
	}
	if b.deltaSubscribers[runID] == nil {
		b.deltaSubscribers[runID] = map[chan agentdto.EphemeralDelta]struct{}{}
	}
	wasEmpty := len(b.deltaSubscribers[runID]) == 0
	b.deltaSubscribers[runID][ch] = struct{}{}
	if wasEmpty {
		if watchRemote, ok := b.remote.(RunDeltaPubSub); ok && watchRemote != nil {
			watchRemote.WatchDeltaRun(runID)
		}
	}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			if set := b.deltaSubscribers[runID]; set != nil {
				delete(set, ch)
				if len(set) == 0 {
					delete(b.deltaSubscribers, runID)
					if unwatchRemote, ok := b.remote.(RunDeltaPubSub); ok && unwatchRemote != nil {
						unwatchRemote.UnwatchDeltaRun(runID)
					}
				}
			}
			b.mu.Unlock()
		})
	}
}

func (b *EventBroker) localPublish(runID string) {
	if b == nil || runID == "" {
		return
	}
	b.mu.Lock()
	for ch := range b.subscribers[runID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	b.mu.Unlock()
}

func (b *EventBroker) localPublishDelta(delta agentdto.EphemeralDelta) {
	if b == nil || delta.RunID == "" || delta.Delta == "" {
		return
	}
	b.mu.Lock()
	for ch := range b.deltaSubscribers[delta.RunID] {
		select {
		case ch <- delta:
		default:
		}
	}
	b.mu.Unlock()
}

// Publish 触发持久化检查点唤醒：本地即时非阻塞通知，远端按 runID 合并去重入异步有界队列，永不阻塞事务提交线程。
func (b *EventBroker) Publish(runID string) {
	if b == nil || runID == "" {
		return
	}
	b.localPublish(runID)
	b.mu.Lock()
	hasRemote := b.remote != nil
	if hasRemote {
		if _, dup := b.pendingNotifySet[runID]; !dup {
			if len(b.pendingNotifyQueue) >= maxPendingRemoteNotifies {
				// 队列满时淘汰最旧唤醒项，持久化事件仍由 SSE 兜底轮询保障最终一致。
				evicted := b.pendingNotifyQueue[0]
				b.pendingNotifyQueue = b.pendingNotifyQueue[1:]
				delete(b.pendingNotifySet, evicted)
			}
			b.pendingNotifySet[runID] = struct{}{}
			b.pendingNotifyQueue = append(b.pendingNotifyQueue, runID)
		}
	}
	b.mu.Unlock()
	if hasRemote {
		select {
		case b.notifySignal <- struct{}{}:
		default:
		}
	}
}

// PublishDelta 推送非持久化临时流式增量（text/reasoning）：本地有界非阻塞直推，跨实例异步有界广播。
func (b *EventBroker) PublishDelta(delta agentdto.EphemeralDelta) {
	if b == nil || strings.TrimSpace(delta.RunID) == "" || delta.Delta == "" {
		return
	}
	b.localPublishDelta(delta)
	b.mu.Lock()
	_, hasDeltaRemote := b.remote.(RunDeltaPubSub)
	b.mu.Unlock()
	if !hasDeltaRemote {
		return
	}
	select {
	case b.remoteDeltaCh <- delta:
	default:
	}
}

func (b *EventBroker) drainPendingNotifies() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pendingNotifyQueue) == 0 {
		return nil
	}
	batch := b.pendingNotifyQueue
	b.pendingNotifyQueue = nil
	clear(b.pendingNotifySet)
	return batch
}

// RunRemoteListener 在单一托管上下文内驱动跨实例检查点通知与临时流增量的异步发送及订阅循环；
// 收到跨实例消息仅触发本地派发（delta 额外按 originID 去重防自回环）；ctx 取消后等待全部子循环收敛退出。
func (b *EventBroker) RunRemoteListener(ctx context.Context) error {
	if b == nil {
		<-ctx.Done()
		return nil
	}
	b.mu.Lock()
	remote := b.remote
	b.mu.Unlock()
	if remote == nil {
		<-ctx.Done()
		return nil
	}
	deltaRemote, hasDeltaRemote := remote.(RunDeltaPubSub)

	var wg sync.WaitGroup
	// 1. 远端检查点唤醒异步发送循环（按 runID 合并去重）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer observability.RecoverGoroutine("agent_event_pubsub", nil)
		flush := func() {
			for _, runID := range b.drainPendingNotifies() {
				if ctx.Err() != nil {
					return
				}
				pubCtx, cancel := context.WithTimeout(ctx, remotePublishTimeout)
				_ = remote.Publish(pubCtx, runID)
				cancel()
			}
		}
		flush()
		for {
			select {
			case <-ctx.Done():
				return
			case <-b.notifySignal:
				flush()
			}
		}
	}()

	// 2. 远端检查点唤醒订阅循环。
	var subErrMu sync.Mutex
	var subErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer observability.RecoverGoroutine("agent_event_pubsub", nil)
		if err := remote.Subscribe(ctx, b.localPublish); err != nil && ctx.Err() == nil {
			subErrMu.Lock()
			if subErr == nil {
				subErr = err
			}
			subErrMu.Unlock()
		}
	}()

	if hasDeltaRemote {
		// 3. 远端临时流增量异步发送循环。
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer observability.RecoverGoroutine("agent_event_pubsub", nil)
			for {
				select {
				case <-ctx.Done():
					return
				case delta := <-b.remoteDeltaCh:
					raw, err := json.Marshal(remoteDeltaEnvelope{OriginID: b.originID, Delta: delta})
					if err != nil {
						continue
					}
					pubCtx, cancel := context.WithTimeout(ctx, remotePublishTimeout)
					_ = deltaRemote.PublishDelta(pubCtx, delta.RunID, raw)
					cancel()
				}
			}
		}()

		// 4. 远端临时流增量订阅循环（跳过本实例 originID 防自回环双倍投递）。
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer observability.RecoverGoroutine("agent_event_pubsub", nil)
			_ = deltaRemote.SubscribeDelta(ctx, func(_ string, payload []byte) {
				var env remoteDeltaEnvelope
				if err := json.Unmarshal(payload, &env); err != nil {
					return
				}
				if env.OriginID != "" && env.OriginID == b.originID {
					return
				}
				b.localPublishDelta(env.Delta)
			})
		}()
	}

	wg.Wait()
	subErrMu.Lock()
	defer subErrMu.Unlock()
	return subErr
}

func marshalEventPayload(kind string, payload any) string {
	if payload == nil {
		return "{}"
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		fallback, _ := json.Marshal(map[string]any{"kind": kind, "error": "payload marshal failed"})
		return string(fallback)
	}
	sanitized := agentservice.SanitizeEventPayload(raw)
	return string(sanitized)
}

// withFencedRunTxStore 在给定事务 Store 内执行 Run 行锁、fence 校验、事件追加与状态更新；
// 不提交事务、不广播，返回更新后的 Run 与是否写入了事件。
func withFencedRunTxStore(
	ctx context.Context,
	tx *repository.Store,
	runID, owner string,
	epoch int64,
	fn func(tx *repository.Store, run *agentdto.AgentRun, emit func(kind string, payload any) error) (map[string]any, error),
) (*agentdto.AgentRun, bool, error) {
	// 先锁定 Run 行再读取与取号，确保并发写入看到最新 revision 与事件序列。
	if err := tx.LockRunForEvents(ctx, runID); err != nil {
		return nil, false, err
	}
	run, found, err := tx.GetRun(ctx, runID)
	if err != nil {
		return nil, false, err
	}
	if !found || run == nil {
		return nil, false, gorm.ErrRecordNotFound
	}
	if !agentservice.IsActiveStatus(run.Status) && !(agentservice.IsWaitingStatus(run.Status) && owner == "") {
		return nil, false, ErrRunClosed
	}
	if owner != "" {
		if run.LeaseOwner != owner || run.LeaseEpoch != epoch {
			return nil, false, ErrStaleLease
		}
		// 强制校验租约有效期：即使尚未被其他实例抢占，过期租约也必须立即拒写。
		if run.LeaseExpiresAt != nil && !run.LeaseExpiresAt.After(time.Now().UTC()) {
			return nil, false, ErrStaleLease
		}
	}
	nextSeq, err := tx.NextEventSequence(ctx, runID)
	if err != nil {
		return nil, false, err
	}
	hadEvents := false
	emit := func(kind string, payload any) error {
		kind = agentservice.NormalizeEventKind(kind)
		event := &agentdto.AgentRunEvent{
			RunID: run.ID, Sequence: nextSeq, Kind: kind,
			PayloadJSON: marshalEventPayload(kind, payload), CreatedAt: time.Now().UTC(),
		}
		if err := tx.AppendEvent(ctx, event); err != nil {
			return err
		}
		nextSeq++
		hadEvents = true
		return nil
	}
	updates, err := fn(tx, run, emit)
	if err != nil {
		return nil, false, err
	}
	if updates == nil {
		updates = map[string]any{}
	}
	updates["revision"] = run.Revision + 1
	updates["updated_at"] = time.Now().UTC()
	if owner != "" {
		ok, err := tx.UpdateRunFenced(ctx, run.ID, run.Revision, owner, epoch, updates)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, ErrStaleLease
		}
	} else {
		ok, err := tx.UpdateRunCAS(ctx, run.ID, run.Revision, updates)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, ErrStaleLease
		}
	}
	return applyRunUpdates(run, updates), hadEvents, nil
}

// withFencedRunTx 在租约 fence 事务内执行状态更新与事件追加；提交后广播 SSE。
// fn 返回的 updates 会合并 revision/updated_at；emit 写入的事件与状态变更同事务提交。
func (s *Service) withFencedRunTx(
	ctx context.Context,
	runID, owner string,
	epoch int64,
	fn func(tx *repository.Store, run *agentdto.AgentRun, emit func(kind string, payload any) error) (map[string]any, error),
) (*agentdto.AgentRun, error) {
	var updatedRun *agentdto.AgentRun
	var hadEvents bool
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		var applyErr error
		updatedRun, hadEvents, applyErr = withFencedRunTxStore(ctx, tx, runID, owner, epoch, fn)
		return applyErr
	})
	if err != nil {
		return nil, err
	}
	if hadEvents {
		s.broker.Publish(runID)
	}
	return updatedRun, nil
}

func applyRunUpdates(run *agentdto.AgentRun, updates map[string]any) *agentdto.AgentRun {
	copyRun := *run
	copyRun.Revision = run.Revision + 1
	copyRun.UpdatedAt = time.Now().UTC()
	for key, value := range updates {
		switch key {
		case "status":
			copyRun.Status, _ = value.(string)
		case "thinking_level":
			copyRun.ThinkingLevel, _ = value.(string)
		case "active_task_id":
			copyRun.ActiveTaskID, _ = value.(string)
		case "error_code":
			copyRun.ErrorCode, _ = value.(string)
		case "error":
			copyRun.Error, _ = value.(string)
		case "completed_at":
			if t, ok := value.(time.Time); ok {
				copyRun.CompletedAt = &t
			}
		case "lease_owner":
			copyRun.LeaseOwner, _ = value.(string)
		case "lease_epoch":
			if epoch, ok := value.(int64); ok {
				copyRun.LeaseEpoch = epoch
			}
		case "state_json":
			copyRun.StateJSON, _ = value.(string)
		}
	}
	return &copyRun
}

// withFencedRunStateTx 在租约 fence 行锁事务内读取并解析最新 run.StateJSON，
// 交由 mutate 原地修改后自动回写 state_json（同时支持追加事件与更新其他列），
// 彻底根除“事务外读旧 state → 事务内整包覆盖”导致的并发 Lost Update。
func (s *Service) withFencedRunStateTx(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	mutate func(tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(kind string, payload any) error) (map[string]any, error),
) (*agentdto.AgentRun, *runState, error) {
	if !fence.Valid() {
		return nil, nil, ErrStaleLease
	}
	var latestState *runState
	updatedRun, err := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		state, parseErr := parseRunState(run.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		extra, mutateErr := mutate(tx, run, state, emit)
		if mutateErr != nil {
			return nil, mutateErr
		}
		updates := make(map[string]any, len(extra)+1)
		for key, value := range extra {
			updates[key] = value
		}
		updates["state_json"] = encodeRunState(state)
		latestState = state
		return updates, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return updatedRun, latestState, nil
}

// mutateStateFenced 在租约 fence 行锁事务内原地修改最新 runState 并回写（可选附带列更新），返回最新状态。
func (s *Service) mutateStateFenced(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	extra map[string]any,
	mutate func(state *runState),
) (*runState, error) {
	_, latest, err := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, state *runState, _ func(string, any) error) (map[string]any, error) {
		if mutate != nil {
			mutate(state)
		}
		return extra, nil
	})
	return latest, err
}

// emitFencedStateEvent 在租约 fence 行锁事务内原地修改最新 runState 并追加单条事件，返回最新状态。
func (s *Service) emitFencedStateEvent(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	kind string,
	payload any,
	extra map[string]any,
	mutate func(state *runState),
) (*runState, error) {
	_, latest, err := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, state *runState, emit func(string, any) error) (map[string]any, error) {
		if mutate != nil {
			mutate(state)
		}
		if err := emit(kind, payload); err != nil {
			return nil, err
		}
		return extra, nil
	})
	return latest, err
}

// appendBridgeEvent 在租约 fence 事务内追加单条事件（不改变 state_json 或业务状态其他字段）。
func (s *Service) appendBridgeEvent(ctx context.Context, runID, owner string, epoch int64, kind string, payload any) error {
	_, err := s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		return nil, emit(kind, payload)
	})
	return err
}

// appendPureUsageEvent 只追加 context_usage 事件，不推进 Run revision/updated_at/state_json/租约或业务状态。
// 事务内先锁 Run 行再取号，复核 owner/epoch/租约有效期与 Run 状态，核对最近同范围记录后去重/防回退；
// 提交成功后唤醒 SSE；重复或迟到回退返回 false 且不广播。
func (s *Service) appendPureUsageEvent(ctx context.Context, runID, owner string, epoch int64, payload agentdto.ContextUsagePayload) (bool, error) {
	if err := agentservice.ValidateContextUsagePayload(payload); err != nil {
		return false, err
	}
	committed := false
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if err := tx.LockRunForEvents(ctx, runID); err != nil {
			return err
		}
		run, found, err := tx.GetRun(ctx, runID)
		if err != nil {
			return err
		}
		if !found || run == nil {
			return gorm.ErrRecordNotFound
		}
		if !agentservice.IsActiveStatus(run.Status) {
			return ErrRunClosed
		}
		if owner != "" && (run.LeaseOwner != owner || run.LeaseEpoch != epoch) {
			return ErrStaleLease
		}
		if run.LeaseExpiresAt != nil && !run.LeaseExpiresAt.After(time.Now().UTC()) {
			return ErrStaleLease
		}
		nextSeq, err := tx.NextEventSequence(ctx, runID)
		if err != nil {
			return err
		}
		latest, err := tx.ContextUsagesUpTo(ctx, runID, nextSeq-1)
		if err != nil {
			return err
		}
		if duplicateOrStaleUsage(latest, payload) {
			return errNoop
		}
		event := &agentdto.AgentRunEvent{
			RunID: run.ID, Sequence: nextSeq, Kind: agentdto.EventContextUsage,
			PayloadJSON: marshalEventPayload(agentdto.EventContextUsage, payload), CreatedAt: time.Now().UTC(),
		}
		if err := tx.AppendEvent(ctx, event); err != nil {
			return err
		}
		committed = true
		return nil
	})
	if errors.Is(err, errNoop) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if committed {
		s.broker.Publish(runID)
	}
	return committed, nil
}

func sameContextUsagePayload(left, right agentdto.ContextUsagePayload) bool {
	rawLeft, errLeft := json.Marshal(left)
	rawRight, errRight := json.Marshal(right)
	return errLeft == nil && errRight == nil && string(rawLeft) == string(rawRight)
}

func duplicateOrStaleUsage(latest []agentdto.RunContextUsageProjection, incoming agentdto.ContextUsagePayload) bool {
	for _, record := range latest {
		if record.Payload.Scope != incoming.Scope {
			continue
		}
		if sameContextUsagePayload(record.Payload, incoming) {
			return true
		}
		if incoming.Scope != agentdto.ContextUsageScopeModelInput {
			return false
		}
		current := record.Payload
		if current.Step > incoming.Step || (current.Step == incoming.Step && current.Attempt > incoming.Attempt) {
			return true
		}
		// 同一尝试的供应商实报不可被迟到的网关初估覆盖。
		if current.Step == incoming.Step && current.Attempt == incoming.Attempt &&
			current.State == agentdto.ContextUsageStateAvailable && current.Source == agentdto.ContextUsageSourceProviderInput &&
			incoming.State == agentdto.ContextUsageStateAvailable && incoming.Source == agentdto.ContextUsageSourceGatewayEstimate {
			return true
		}
		return false
	}
	return false
}

// ListEventsAfter 读取 seq 大于 after 的事件，供 SSE 游标续放。
func (s *Service) ListEventsAfter(ctx context.Context, runID string, after int64, limit int) ([]agentdto.RunEvent, bool, error) {
	events, err := s.store.ListEventsAfter(ctx, runID, after, limit)
	if err != nil {
		return nil, false, err
	}
	out := make([]agentdto.RunEvent, 0, len(events))
	for _, event := range events {
		out = append(out, agentdto.RunEvent{
			RunID: event.RunID, Sequence: event.Sequence, Kind: event.Kind,
			Payload: json.RawMessage(event.PayloadJSON), CreatedAt: event.CreatedAt,
		})
	}
	return out, len(events) == limit, nil
}
