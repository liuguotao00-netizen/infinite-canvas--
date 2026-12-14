package service

import (
	"log"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	taskTextStreamFlushBytes    = 2 << 10
	taskTextStreamFlushInterval = 500 * time.Millisecond
)

// TaskTextDeltaEvent 是已经写入 task_text_deltas 的一段增量。
type TaskTextDeltaEvent struct {
	TaskID    string
	UserID    string
	Sequence  int64
	Content   string
	CreatedAt time.Time
	Terminal  bool
	Status    string
	Task      map[string]any
}

type taskTextStreamHub struct {
	mu   sync.Mutex
	subs map[string]map[chan TaskTextDeltaEvent]struct{}
}

func newTaskTextStreamHub() *taskTextStreamHub {
	return &taskTextStreamHub{subs: map[string]map[chan TaskTextDeltaEvent]struct{}{}}
}

var textStreamHub = newTaskTextStreamHub()

// SubscribeTaskTextDeltas 订阅某个任务后续持久化的文本增量。取消函数会关闭通道。
func SubscribeTaskTextDeltas(taskID string) (<-chan TaskTextDeltaEvent, func()) {
	return textStreamHub.Subscribe(taskID)
}

func (h *taskTextStreamHub) Subscribe(taskID string) (<-chan TaskTextDeltaEvent, func()) {
	taskID = strings.TrimSpace(taskID)
	ch := make(chan TaskTextDeltaEvent, 32)
	if h == nil || taskID == "" {
		close(ch)
		return ch, func() {}
	}
	h.mu.Lock()
	if h.subs[taskID] == nil {
		h.subs[taskID] = map[chan TaskTextDeltaEvent]struct{}{}
	}
	h.subs[taskID][ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs[taskID], ch)
			if len(h.subs[taskID]) == 0 {
				delete(h.subs, taskID)
			}
			h.mu.Unlock()
			close(ch)
		})
	}
	return ch, cancel
}

func (h *taskTextStreamHub) publish(event TaskTextDeltaEvent) {
	if h == nil || event.TaskID == "" || (!event.Terminal && event.Content == "") {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[event.TaskID] {
		select {
		case ch <- event:
		default:
		}
	}
}

// AppendTaskTextDelta 写入下一段文本增量，并通知内存订阅者。
func AppendTaskTextDelta(userID, taskID, content string) (*model.TaskTextDelta, error) {
	item, err := repository.AppendTaskTextDelta(userID, taskID, content)
	if err != nil {
		return nil, err
	}
	textStreamHub.publish(TaskTextDeltaEvent{
		TaskID:    item.TaskID,
		UserID:    item.UserID,
		Sequence:  item.Sequence,
		Content:   item.Content,
		CreatedAt: item.CreatedAt,
	})
	return &item, nil
}

// ListTaskTextDeltas 返回 sequence 大于 after 的增量，按序号升序，最多 1000 条。
func ListTaskTextDeltas(userID, taskID string, after int64) ([]model.TaskTextDelta, error) {
	return repository.ListTaskTextDeltas(userID, taskID, after, 1000)
}

// PublishCanvasTextTerminal 通知订阅者任务已经进入终态。快照来自最新任务记录。
func PublishCanvasTextTerminal(userID, taskID string) {
	userID = strings.TrimSpace(userID)
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}
	status := ""
	var snapshot map[string]any
	if task, found, err := repository.GetTaskForUser(userID, taskID); err == nil && found && task != nil {
		snapshot = UnifiedTaskPublicResponse(task)
		status, _ = snapshot["status"].(string)
	}
	textStreamHub.publish(TaskTextDeltaEvent{
		TaskID:   taskID,
		UserID:   userID,
		Terminal: true,
		Status:   status,
		Task:     snapshot,
	})
}

// taskTextStreamPublisher 把模型增量攒成片段再落库。落库失败只停止后续持久化，不把生成任务判失败。
type taskTextStreamPublisher struct {
	userID   string
	taskID   string
	mu       sync.Mutex
	buffer   strings.Builder
	timer    *time.Timer
	disabled bool
	closed   bool
}

func newTaskTextStreamPublisher(userID, taskID string) *taskTextStreamPublisher {
	return &taskTextStreamPublisher{userID: strings.TrimSpace(userID), taskID: strings.TrimSpace(taskID)}
}

func (p *taskTextStreamPublisher) Publish(delta string) {
	if p == nil || delta == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.disabled || p.closed {
		return
	}
	p.buffer.WriteString(delta)
	if p.buffer.Len() >= taskTextStreamFlushBytes {
		p.flushLocked()
		return
	}
	if p.timer == nil {
		p.timer = time.AfterFunc(taskTextStreamFlushInterval, p.flush)
	}
}

func (p *taskTextStreamPublisher) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.flushLocked()
}

func (p *taskTextStreamPublisher) flush() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flushLocked()
}

func (p *taskTextStreamPublisher) flushLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.disabled || p.buffer.Len() == 0 {
		return
	}
	content := p.buffer.String()
	p.buffer.Reset()
	if _, err := AppendTaskTextDelta(p.userID, p.taskID, content); err != nil {
		p.disabled = true
		log.Printf("text stream persist degraded task=%s err=%v", p.taskID, err)
	}
}
