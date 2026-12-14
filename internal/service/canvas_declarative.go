package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type declarativeSubmitHold struct {
	UpstreamTaskID string
	Stage          string
	PollDelay      time.Duration
	Hold           bool
}

// classifyDeclarativeSubmit 把声明式提交分成「交给轮询」和「已经有成片」。
// 分离式排队（ProviderStatePendingError 且 Detached）只记录上游任务 ID，不当作失败。
func classifyDeclarativeSubmit(out map[string]interface{}, submitErr error, mode string) (declarativeSubmitHold, error) {
	if submitErr != nil {
		var pending ProviderStatePendingError
		if errors.As(submitErr, &pending) {
			id := strings.TrimSpace(pending.TaskID)
			if id == "" {
				return declarativeSubmitHold{}, submitErr
			}
			return declarativeSubmitHold{
				UpstreamTaskID: id,
				Stage:          strings.TrimSpace(pending.Stage),
				PollDelay:      declarativePendingDelay(pending),
				Hold:           true,
			}, nil
		}
		return declarativeSubmitHold{}, submitErr
	}
	if declarativeResultReady(mode, out) {
		return declarativeSubmitHold{UpstreamTaskID: mapString(out, "taskId")}, nil
	}
	id := mapString(out, "taskId")
	if id == "" {
		return declarativeSubmitHold{}, errors.New("声明式协议未返回任务 ID 或同步结果")
	}
	return declarativeSubmitHold{UpstreamTaskID: id, Stage: mapString(out, "stage"), Hold: true}, nil
}

func declarativePendingDelay(pending ProviderStatePendingError) time.Duration {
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
	return mapString(out, "taskId") == "" && mapString(out, "url") != ""
}

func declarativeAudioResultReady(out map[string]interface{}) bool {
	if _, ok := out["audio"].(map[string]interface{}); ok {
		return true
	}
	if items, ok := out["audios"].([]interface{}); ok && len(items) > 0 {
		return true
	}
	return mapString(out, "taskId") == "" && mapString(out, "url") != ""
}

func bumpCanvasPollProgress(progress int) int {
	if progress < 90 {
		progress += 5
	}
	if progress < 10 {
		progress = 10
	}
	return progress
}

func canvasDeclarativePollBody(requestBody, contentType string) ([]byte, string) {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	body := []byte(strings.TrimSpace(requestBody))
	if (ct == "" || ct == "application/json" || ct == "text/json") && len(body) > 0 && json.Valid(body) {
		return body, "application/json"
	}
	return []byte("{}"), "application/json"
}

func imageURLsFromDeclarativeResult(result map[string]interface{}) ([]string, string, int64, error) {
	collect := func(key string) ([]string, string, int64, error) {
		raw, ok := result[key]
		if !ok {
			return nil, "", 0, fmt.Errorf("声明式结果缺少 %s", key)
		}
		switch items := raw.(type) {
		case []string:
			if len(items) == 0 {
				return nil, "", 0, fmt.Errorf("声明式结果没有图片地址")
			}
			return items, "", 0, nil
		case []interface{}:
			urls := make([]string, 0, len(items))
			var mimeType string
			var size int64
			for _, item := range items {
				m, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				u := firstNonEmpty(mapString(m, "dataUrl"), mapString(m, "url"))
				if u == "" {
					continue
				}
				urls = append(urls, u)
				if mimeType == "" {
					mimeType = mapString(m, "mimeType")
				}
				if v, ok := m["bytes"].(int); ok {
					size += int64(v)
				}
				if v, ok := m["bytes"].(float64); ok {
					size += int64(v)
				}
			}
			if len(urls) == 0 {
				return nil, "", 0, fmt.Errorf("声明式结果没有图片地址")
			}
			return urls, mimeType, size, nil
		}
		return nil, "", 0, fmt.Errorf("声明式图片结果格式无效")
	}
	if urls, mime, size, err := collect("images"); err == nil {
		return urls, mime, size, nil
	} else if u := mapString(result, "url"); u != "" {
		return []string{u}, mapString(result, "mimeType"), 0, nil
	} else {
		return nil, "", 0, err
	}
}

func audioURLFromDeclarativeResult(result map[string]interface{}) (string, string, int64, error) {
	if item, ok := result["audio"].(map[string]interface{}); ok {
		u := firstNonEmpty(mapString(item, "dataUrl"), mapString(item, "url"))
		if u != "" {
			return u, mapString(item, "mimeType"), 0, nil
		}
	}
	if urls, ok := result["audios"].([]interface{}); ok && len(urls) > 0 {
		if m, ok := urls[0].(map[string]interface{}); ok {
			u := firstNonEmpty(mapString(m, "dataUrl"), mapString(m, "url"))
			if u != "" {
				return u, mapString(m, "mimeType"), 0, nil
			}
		}
	}
	if u := mapString(result, "url"); u != "" {
		return u, mapString(result, "mimeType"), 0, nil
	}
	return "", "", 0, fmt.Errorf("声明式结果没有音频地址")
}

func mapString(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}
