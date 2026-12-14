package service

import (
	"errors"
	"strings"
)

func videoURLFromDeclarativeResult(result map[string]interface{}) (string, error) {
	if item, ok := result["video"].(map[string]interface{}); ok {
		u := firstNonEmpty(mapString(item, "dataUrl"), mapString(item, "url"))
		if u != "" {
			return u, nil
		}
	}
	if items, ok := result["videos"].([]interface{}); ok && len(items) > 0 {
		if m, ok := items[0].(map[string]interface{}); ok {
			u := firstNonEmpty(mapString(m, "dataUrl"), mapString(m, "url"))
			if u != "" {
				return u, nil
			}
		}
	}
	if items, ok := result["images"].([]interface{}); ok && len(items) > 0 {
		if m, ok := items[0].(map[string]interface{}); ok {
			u := firstNonEmpty(mapString(m, "dataUrl"), mapString(m, "url"))
			if u != "" {
				return u, nil
			}
		}
	}
	if u := mapString(result, "url"); u != "" {
		return u, nil
	}
	return "", errors.New("声明式视频结果没有地址")
}

// VideoTaskCreateFromDeclarativeSubmit 从声明式视频提交结果里取出上游任务 ID、状态和成片地址。
func VideoTaskCreateFromDeclarativeSubmit(out map[string]interface{}, modelName string) (upstreamTaskID, status, videoURL string, progress int) {
	upstreamTaskID = mapString(out, "taskId")
	status = strings.ToLower(mapString(out, "status"))
	if status == "" {
		status = "processing"
	}
	if url, err := videoURLFromDeclarativeResult(out); err == nil && url != "" {
		videoURL = url
		status = "completed"
		progress = 100
		return
	}
	progress = 5
	if status == "succeeded" || status == "completed" {
		status = "processing"
	}
	_ = modelName
	return
}
