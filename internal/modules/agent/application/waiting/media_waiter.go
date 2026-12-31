package waiting

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/observability"
)

const (
	defaultFastFallbackInterval = 15 * time.Second
	defaultSlowFallbackInterval = 30 * time.Second
	defaultSlowAfterTicks       = 2
	defaultMaxConsecutiveErrors = 10
)

// ErrPermanentObserveError 标识媒体观察遇到永久不可恢复错误（如任务或画布节点 404 不存在）。
// MediaWaiterPool 命中该哨兵或连续错误达阈值时立即收敛 Attempt 为 failed 并退出 watcher 协程，杜绝 goroutine 泄漏。
var ErrPermanentObserveError = errors.New("permanent media observe error")

// MediaObserveFunc 在收到任务终态通知或低频兜底触发时观察单笔已提交媒体任务。
// 返回 done=true 表示任务已收敛（含画布回写与 Attempt 终态落库），观察协程立即退出。
// 关键契约：即便对应 Run 已被用户取消或进入终态，观察协程仍继续静默观察，
// 拿到终态后仅做画布回写与 Attempt 收敛，绝不唤醒已终态 Run。
type MediaObserveFunc func(ctx context.Context, card agentdto.ActionCard, taskID string) (done bool, err error)

// MediaWaiterOptions 控制 MediaWaiterPool 的兜底频率、永久失败回调与日志器。
type MediaWaiterOptions struct {
	FastInterval         time.Duration
	SlowInterval         time.Duration
	SlowAfterTicks       int
	MaxConsecutiveErrors int
	Logger               *slog.Logger
	OnDone               func(intentID, taskID string)
	OnPermanentFailure   func(ctx context.Context, card agentdto.ActionCard, taskID string, err error)
}

type mediaWatcher struct {
	intentID string
	taskID   string
	card     agentdto.ActionCard
	wakeCh   chan struct{}
}

// MediaWaiterPool 是托管的异步媒体任务观察池：
//   - 按 intentID 去重（watchers map[string]*mediaWatcher），并维护 taskID -> intentID O(1) 倒排索引；
//   - 通过 NotifyTaskDone(taskID) 非阻塞唤醒 wakeCh 实现零轮询秒级响应；
//   - 以低频兜底定时器（默认 15s → 30s）防止跨实例或瞬时丢通知导致的永久悬挂；
//   - Close() 统一取消根上下文并等待全部观察协程体面退出。
type MediaWaiterPool struct {
	mu                   sync.Mutex
	watchers             map[string]*mediaWatcher
	taskIndex            map[string]string
	closed               bool
	rootCtx              context.Context
	cancel               context.CancelFunc
	wg                   sync.WaitGroup
	observe              MediaObserveFunc
	fastInterval         time.Duration
	slowInterval         time.Duration
	slowAfterTicks       int
	maxConsecutiveErrors int
	logger               *slog.Logger
	onDone               func(intentID, taskID string)
	onPermanentFailure   func(ctx context.Context, card agentdto.ActionCard, taskID string, err error)
}

// NewMediaWaiterPool 构造托管媒体观察池。
func NewMediaWaiterPool(observe MediaObserveFunc, opts ...MediaWaiterOptions) *MediaWaiterPool {
	var opt MediaWaiterOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	fast := opt.FastInterval
	if fast <= 0 {
		fast = defaultFastFallbackInterval
	}
	slow := opt.SlowInterval
	if slow <= 0 {
		slow = defaultSlowFallbackInterval
	}
	if slow < fast {
		slow = fast
	}
	slowAfter := opt.SlowAfterTicks
	if slowAfter <= 0 {
		slowAfter = defaultSlowAfterTicks
	}
	maxConsecErrs := opt.MaxConsecutiveErrors
	if maxConsecErrs <= 0 {
		maxConsecErrs = defaultMaxConsecutiveErrors
	}
	logger := opt.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &MediaWaiterPool{
		watchers:             make(map[string]*mediaWatcher),
		taskIndex:            make(map[string]string),
		rootCtx:              ctx,
		cancel:               cancel,
		observe:              observe,
		fastInterval:         fast,
		slowInterval:         slow,
		slowAfterTicks:       slowAfter,
		maxConsecutiveErrors: maxConsecErrs,
		logger:               logger,
		onDone:               opt.OnDone,
		onPermanentFailure:   opt.OnPermanentFailure,
	}
}

// Watch 登记一条已提交媒体任务的观察协程（按 intentID 去重）；
// 若该 intentID 已在观察中，仅刷新 taskID 索引并触发一次即时检查，不重复启动协程。
func (p *MediaWaiterPool) Watch(card agentdto.ActionCard, taskID string) bool {
	intentID := strings.TrimSpace(card.Intent.ID)
	taskID = strings.TrimSpace(taskID)
	if intentID == "" || taskID == "" || p.observe == nil {
		return false
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false
	}
	if existing, ok := p.watchers[intentID]; ok {
		if existing.taskID != taskID {
			if existing.taskID != "" {
				delete(p.taskIndex, existing.taskID)
			}
			existing.taskID = taskID
			p.taskIndex[taskID] = intentID
		}
		existing.card = card
		signalNonBlocking(existing.wakeCh)
		p.mu.Unlock()
		return true
	}
	watcher := &mediaWatcher{
		intentID: intentID,
		taskID:   taskID,
		card:     card,
		wakeCh:   make(chan struct{}, 1),
	}
	// 注册后立即投递一次非阻塞首检信号，彻底消灭“建单完成与 Watch() 之间任务已终态”导致的 15s 盲区。
	signalNonBlocking(watcher.wakeCh)
	p.watchers[intentID] = watcher
	p.taskIndex[taskID] = intentID
	p.wg.Add(1)
	p.mu.Unlock()

	go p.runWatcher(watcher)
	return true
}

// NotifyTaskDone 以 O(1) 复杂度非阻塞唤醒对应媒体任务的观察协程，实现零轮询秒级响应。
func (p *MediaWaiterPool) NotifyTaskDone(taskID string) bool {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return false
	}
	p.mu.Lock()
	intentID, ok := p.taskIndex[taskID]
	if !ok {
		p.mu.Unlock()
		return false
	}
	watcher := p.watchers[intentID]
	p.mu.Unlock()
	if watcher == nil {
		return false
	}
	signalNonBlocking(watcher.wakeCh)
	return true
}

// ActiveCount 返回当前仍在静默观察中的任务数。
func (p *MediaWaiterPool) ActiveCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.watchers)
}

// Close 停止接受新观察任务并等待全部活跃观察协程退出。
func (p *MediaWaiterPool) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		p.wg.Wait()
		return
	}
	p.closed = true
	p.cancel()
	p.mu.Unlock()
	p.wg.Wait()
}

func (p *MediaWaiterPool) runWatcher(w *mediaWatcher) {
	defer p.wg.Done()
	defer p.removeWatcher(w)
	defer observability.RecoverGoroutine("agent_media_waiter", nil)

	ticks := 0
	consecutiveErrors := 0
	timer := time.NewTimer(p.fastInterval)
	defer timer.Stop()

	for {
		select {
		case <-p.rootCtx.Done():
			return
		case <-w.wakeCh:
			if p.checkOnce(w, &consecutiveErrors) {
				return
			}
			resetTimer(timer, p.nextInterval(ticks))
		case <-timer.C:
			ticks++
			if p.checkOnce(w, &consecutiveErrors) {
				return
			}
			resetTimer(timer, p.nextInterval(ticks))
		}
	}
}

func (p *MediaWaiterPool) checkOnce(w *mediaWatcher, consecutiveErrors *int) bool {
	p.mu.Lock()
	card := w.card
	taskID := w.taskID
	p.mu.Unlock()

	done, err := p.observe(p.rootCtx, card, taskID)
	if err == nil {
		*consecutiveErrors = 0
		return done
	}
	if p.rootCtx.Err() != nil {
		return true
	}
	*consecutiveErrors++
	isPermanent := errors.Is(err, ErrPermanentObserveError) || *consecutiveErrors >= p.maxConsecutiveErrors
	p.logger.Warn("media waiter observe failed",
		"intent_id", w.intentID,
		"task_id", taskID,
		"consecutive_errors", *consecutiveErrors,
		"permanent", isPermanent,
		"err", err,
	)
	if isPermanent {
		if p.onPermanentFailure != nil {
			p.onPermanentFailure(p.rootCtx, card, taskID, err)
		}
		return true
	}
	return done
}

func (p *MediaWaiterPool) nextInterval(ticks int) time.Duration {
	if ticks >= p.slowAfterTicks {
		return p.slowInterval
	}
	return p.fastInterval
}

func (p *MediaWaiterPool) removeWatcher(w *mediaWatcher) {
	p.mu.Lock()
	if current, ok := p.watchers[w.intentID]; ok && current == w {
		delete(p.watchers, w.intentID)
	}
	if mapped, ok := p.taskIndex[w.taskID]; ok && mapped == w.intentID {
		delete(p.taskIndex, w.taskID)
	}
	onDone := p.onDone
	p.mu.Unlock()
	if onDone != nil {
		onDone(w.intentID, w.taskID)
	}
}

func signalNonBlocking(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func resetTimer(timer *time.Timer, d time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(d)
}
