package service

import (
	"errors"
	"strings"
	"time"
)

type DeclarativeSubmitHold struct {
	UpstreamTaskID string
	Stage          string
	PollDelay      time.Duration
	Hold           bool
}

// classifyDeclarativeSubmit 把声明式提交分成「交给轮询」和「已经有成片」。
// 分离式排队（ProviderStatePendingError 且 Detached）只记录上游任务 ID，不当作失败。
func ClassifyDeclarativeSubmit(out map[string]interface{}, submitErr error, mode string) (DeclarativeSubmitHold, error) {
	if submitErr != nil {
		var pending ProviderStatePendingError
		if errors.As(submitErr, &pending) {
			id := strings.TrimSpace(pending.TaskID)
			if id == "" {
				return DeclarativeSubmitHold{}, submitErr
			}
			return DeclarativeSubmitHold{
				UpstreamTaskID: id,
				Stage:          strings.TrimSpace(pending.Stage),
				PollDelay:      DeclarativePendingDelay(pending),
				Hold:           true,
			}, nil
		}
		return DeclarativeSubmitHold{}, submitErr
	}
	if declarativeResultReady(mode, out) {
		return DeclarativeSubmitHold{UpstreamTaskID: MapString(out, "taskId")}, nil
	}
	id := MapString(out, "taskId")
	if id == "" {
		return DeclarativeSubmitHold{}, errors.New("声明式协议未返回任务 ID 或同步结果")
	}
	return DeclarativeSubmitHold{UpstreamTaskID: id, Stage: MapString(out, "stage"), Hold: true}, nil
}

func DeclarativePendingDelay(pending ProviderStatePendingError) time.Duration {
	if pending.Detached {
		return pending.PollDelay
	}
	return 0
}

func declarativeResultReady(mode string, out map[string]interface{}) bool {
	if out == nil {
		return false
	}
	switch strings.TrimSpace(mode) {
	case "image":
		return declarativeImageResultReady(out)
	case "audio":
		return declarativeAudioResultReady(out)
	default:
		return false
	}
}

func declarativeImageResultReady(out map[string]interface{}) bool {
	switch items := out["images"].(type) {
	case []string:
		return len(items) > 0
	case []interface{}:
		return len(items) > 0
	}
	return MapString(out, "taskId") == "" && MapString(out, "url") != ""
}

func declarativeAudioResultReady(out map[string]interface{}) bool {
	if _, ok := out["audio"].(map[string]interface{}); ok {
		return true
	}
	if items, ok := out["audios"].([]interface{}); ok && len(items) > 0 {
		return true
	}
	return MapString(out, "taskId") == "" && MapString(out, "url") != ""
}

func BumpCanvasPollProgress(progress int) int {
	if progress < 90 {
		progress += 5
	}
	if progress < 10 {
		progress = 10
	}
	return progress
}

func MapString(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}
