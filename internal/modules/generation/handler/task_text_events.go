package generation

import (
	"encoding/json"
	"fmt"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// TaskTextEvents 影策同构：SSE 推送 canvas_text 增量；?after=sequence 续传。
func (endpoints Endpoints) TaskTextEvents(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		httpx.Fail(w, "缺少任务 ID")
		return
	}
	task, found, err := endpoints.TaskTextEventsUseCases.GetUserTask(user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !found || task == nil || task.Type != "canvas_text" {
		httpx.FailWithStatus(w, http.StatusNotFound, "任务不存在")
		return
	}
	// 入参可能是 clientTaskId：订阅与增量查询统一使用服务端任务 ID。
	id = task.ID

	after, cursorErr := textEventCursor(r)
	if cursorErr != nil {
		httpx.FailWithStatus(w, http.StatusBadRequest, cursorErr.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.Fail(w, "当前连接不支持事件流")
		return
	}
	events, cancel := endpoints.TaskTextEventsUseCases.Runtime.Subscribe(id)
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	writeSSE := func(event string, idSeq int64, payload any) bool {
		raw, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return false
		}
		if idSeq > 0 {
			if _, err := fmt.Fprintf(w, "id: %d\n", idSeq); err != nil {
				return false
			}
		}
		if event != "" {
			if _, err := fmt.Fprintf(w, "event: %s\n", event); err != nil {
				return false
			}
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	lastSeq := after
	writeDeltas := func() bool {
		history, listErr := endpoints.TaskTextEventsUseCases.ListTaskTextDeltas(user.ID, id, lastSeq)
		if listErr != nil {
			_ = writeSSE("error", 0, taskTextErrorPayload{Message: "读取文本增量失败"})
			return false
		}
		for _, item := range history {
			if item.Sequence <= lastSeq {
				continue
			}
			lastSeq = item.Sequence
			kind := strings.TrimSpace(item.Kind)
			if kind == "" {
				kind = "text"
			}
			if !writeSSE("delta", item.Sequence, taskTextDeltaPayload{
				Sequence: item.Sequence,
				Kind:     kind,
				Content:  item.Content,
			}) {
				return false
			}
		}
		return true
	}
	writeDone := func(current generationsvc.TaskSummary) bool {
		if !canvasTextTerminal(string(current.Status)) {
			return false
		}
		if !writeDeltas() {
			return true
		}
		_ = writeSSE("done", 0, current)
		return true
	}
	snapshot := endpoints.TaskTextEventsUseCases.TaskSummaryForOutput(task)
	if !writeDeltas() {
		return
	}
	if writeDone(snapshot) {
		return
	}

	poll := time.NewTicker(800 * time.Millisecond)
	heartbeat := time.NewTicker(15 * time.Second)
	defer poll.Stop()
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-endpoints.ShutdownCh:
			return
		case event, open := <-events:
			if !open {
				return
			}
			if event.Terminal {
				current, foundNow, lookupErr := endpoints.TaskTextEventsUseCases.GetUserTask(user.ID, id)
				if lookupErr != nil || !foundNow || current == nil || current.Type != "canvas_text" {
					_ = writeSSE("error", 0, taskTextErrorPayload{Message: "任务已消失"})
					return
				}
				if writeDone(endpoints.TaskTextEventsUseCases.TaskSummaryForOutput(current)) {
					return
				}
				continue
			}
			if !writeDeltas() {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-poll.C:
			current, foundNow, lookupErr := endpoints.TaskTextEventsUseCases.GetUserTask(user.ID, id)
			if lookupErr != nil || !foundNow || current == nil || current.Type != "canvas_text" {
				_ = writeSSE("error", 0, taskTextErrorPayload{Message: "任务已消失"})
				return
			}
			if !writeDeltas() {
				return
			}
			if writeDone(endpoints.TaskTextEventsUseCases.TaskSummaryForOutput(current)) {
				return
			}
		}
	}
}

func canvasTextTerminal(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "failed", "cancelled", "canceled":
		return true
	default:
		return false
	}
}

func textEventCursor(r *http.Request) (int64, error) {
	var cursor int64
	for _, raw := range []string{r.URL.Query().Get("after"), r.Header.Get("Last-Event-ID")} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			return 0, fmt.Errorf("after 或 Last-Event-ID 必须是非负整数")
		}
		if value > cursor {
			cursor = value
		}
	}
	return cursor, nil
}
