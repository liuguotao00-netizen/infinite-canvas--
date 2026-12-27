package generation

import (
	"context"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/protocol"
	"sync"
	"time"
)

// Runtime 每个应用实例独立持有。数据库决定任务状态，内存事件只用于提前唤醒。
type Runtime struct {
	wake     chan struct{}
	media    chan struct{}
	mu       sync.Mutex
	subs     map[string]map[chan TextEvent]struct{}
	registry func() (*protocol.Registry, error)
}

func NewRuntime(registry func() (*protocol.Registry, error)) *Runtime {
	return &Runtime{registry: registry, wake: make(chan struct{}, 1), media: make(chan struct{}, 2), subs: make(map[string]map[chan TextEvent]struct{})}
}
func (r *Runtime) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// MaxConcurrentTasks 是单个 Runtime 实例同时执行的统一任务上限，避免领取循环无界扩张 goroutine。
const MaxConcurrentTasks = 4

// Run 在并发上限内领取并执行任务；ctx 取消后停止领取并等待所有在途任务退出。
// 关闭期间不关闭唤醒通道，允许迟到的提交完成。
// done 只是非阻塞完成信号（容量 1），发送发生在 wg.Done 之前且永不阻塞，避免关停 wg.Wait 死锁。
func (r *Runtime) Run(ctx context.Context, claim func() func()) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, MaxConcurrentTasks)
	done := make(chan struct{}, 1)
	for ctx.Err() == nil {
		for ctx.Err() == nil {
			select {
			case slots <- struct{}{}:
				if run := claim(); run != nil {
					wg.Add(1)
					go func() {
						defer wg.Done()
						defer r.Wake()
						defer func() {
							<-slots
							select {
							case done <- struct{}{}:
							default:
							}
						}()
						defer observability.RecoverGoroutine("generation_runtime", nil)
						run()
					}()
					continue
				}
				<-slots
			default:
			}
			break
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-r.wake:
		case <-done:
		}
	}
	return nil
}

// TryMedia 返回仅释放一次的函数；拥塞时由任务状态机延迟重试。
func (r *Runtime) TryMedia() func() {
	select {
	case r.media <- struct{}{}:
		return sync.OnceFunc(func() { <-r.media })
	default:
		return nil
	}
}

type TextEvent struct{ Terminal bool }

func (r *Runtime) Subscribe(id string) (<-chan TextEvent, func()) {
	ch := make(chan TextEvent, 32)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.subs == nil || id == "" {
		close(ch)
		return ch, func() {}
	}
	if r.subs[id] == nil {
		r.subs[id] = make(map[chan TextEvent]struct{})
	}
	r.subs[id][ch] = struct{}{}
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := r.subs[id][ch]; ok {
			delete(r.subs[id], ch)
			close(ch)
			if len(r.subs[id]) == 0 {
				delete(r.subs, id)
			}
		}
	}
}
func (r *Runtime) Notify(id string, terminal bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ch := range r.subs[id] {
		select {
		case ch <- TextEvent{Terminal: terminal}:
		default:
		}
	}
}
func (r *Runtime) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, group := range r.subs {
		for ch := range group {
			close(ch)
		}
	}
	r.subs = nil
}
