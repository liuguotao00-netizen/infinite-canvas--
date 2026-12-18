package service

import (
	"fmt"
	"time"
)

// ProviderStatePendingError 表示上游任务仍在排队/生成，宿主应继续轮询原任务 ID。
type ProviderStatePendingError struct {
	TaskID    string
	Stage     string
	Detached  bool
	PollDelay time.Duration
	Cause     error
}

func (e ProviderStatePendingError) Error() string {
	if e.Detached {
		return fmt.Sprintf("上游任务仍在排队或生成，将继续查询原任务（任务 %s）", e.TaskID)
	}
	return fmt.Sprintf("上游任务状态尚未同步，将继续查询原任务（任务 %s）", e.TaskID)
}

func (e ProviderStatePendingError) Unwrap() error { return e.Cause }

func detachedProtocolPending(taskID, stage string, queueAhead int, retryAfter time.Duration) error {
	return ProviderStatePendingError{
		TaskID:    taskID,
		Stage:     stage,
		Detached:  true,
		PollDelay: maxDuration(detachedPollDelay(queueAhead), retryAfter),
	}
}

func detachedPollDelay(queueAhead int) time.Duration {
	switch {
	case queueAhead > 500:
		return 2 * time.Minute
	case queueAhead > 100:
		return time.Minute
	case queueAhead > 20:
		return 30 * time.Second
	default:
		return 15 * time.Second
	}
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
