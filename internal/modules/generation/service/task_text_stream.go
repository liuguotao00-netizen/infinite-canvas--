package service

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	gorm "gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"
	"mfncanvas/internal/platform/observability"
)

const (
	taskTextStreamFlushBytes    = 2 << 10
	taskTextStreamFlushInterval = 80 * time.Millisecond
)

type taskTextStreamChunk struct {
	kind    string
	content strings.Builder
}

// taskTextStreamPublisher 把模型增量攒成片段再落库。落库失败只停止后续持久化，不把生成任务判失败。
type TaskTextStreamPublisher struct {
	Store *gorm.DB

	notify   func(string, bool)
	userID   string
	taskID   string
	mu       sync.Mutex
	buffer   []*taskTextStreamChunk
	size     int
	timer    *time.Timer
	disabled bool
	closed   bool
}

func NewTaskTextStreamPublisher(store *gorm.DB, userID, taskID string, notify func(string, bool)) *TaskTextStreamPublisher {
	return &TaskTextStreamPublisher{Store: store, notify: notify, userID: strings.TrimSpace(userID), taskID: strings.TrimSpace(taskID)}
}

func (p *TaskTextStreamPublisher) Publish(kind, delta string) {
	if p == nil || delta == "" {
		return
	}
	if strings.TrimSpace(kind) != "reasoning" {
		kind = "text"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.disabled || p.closed {
		return
	}
	if len(p.buffer) == 0 || p.buffer[len(p.buffer)-1].kind != kind {
		p.buffer = append(p.buffer, &taskTextStreamChunk{kind: kind})
	}
	p.buffer[len(p.buffer)-1].content.WriteString(delta)
	p.size += len(delta)
	if p.size >= taskTextStreamFlushBytes {
		p.flushLocked()
		return
	}
	if p.timer == nil {
		p.timer = time.AfterFunc(taskTextStreamFlushInterval, p.flush)
	}
}

func (p *TaskTextStreamPublisher) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.flushLocked()
}

func (p *TaskTextStreamPublisher) flush() {
	if p == nil {
		return
	}
	defer observability.RecoverGoroutine("generation_text_stream", func(any) {
		p.mu.Lock()
		p.disabled = true
		p.mu.Unlock()
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flushLocked()
}

// Degraded 返回文本流增量落库是否已降级（仅停止后续增量持久化，不影响任务成功与计费）。
func (p *TaskTextStreamPublisher) Degraded() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.disabled
}

func (p *TaskTextStreamPublisher) flushLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.disabled || len(p.buffer) == 0 {
		return
	}
	chunks := p.buffer
	p.buffer = nil
	p.size = 0
	for _, chunk := range chunks {
		if _, err := generationrepository.NewStore(p.Store).AppendTaskTextDelta(p.userID, p.taskID, chunk.kind, chunk.content.String()); err != nil {
			p.disabled = true
			slog.Warn(fmt.Sprintf("text stream persist degraded task=%s err=%v", p.taskID, err))
			return
		}
	}
	if p.notify != nil {
		p.notify(p.taskID, false)
	}
}
