package application

import (
	"errors"
	kernel "mfncanvas/internal/platform/kernel"

	generationsvc "mfncanvas/internal/modules/generation/service"
	"strings"
)

func VideoURLFromDeclarativeResult(result map[string]interface{}) (string, error) {
	if item, ok := result["video"].(map[string]interface{}); ok {
		u := kernel.FirstNonBlankRaw(generationsvc.MapString(item, "dataUrl"), generationsvc.MapString(item, "url"))
		if u != "" {
			return u, nil
		}
	}
	if items, ok := result["videos"].([]interface{}); ok && len(items) > 0 {
		if m, ok := items[0].(map[string]interface{}); ok {
			u := kernel.FirstNonBlankRaw(generationsvc.MapString(m, "dataUrl"), generationsvc.MapString(m, "url"))
			if u != "" {
				return u, nil
			}
		}
	}
	if items, ok := result["images"].([]interface{}); ok && len(items) > 0 {
		if m, ok := items[0].(map[string]interface{}); ok {
			u := kernel.FirstNonBlankRaw(generationsvc.MapString(m, "dataUrl"), generationsvc.MapString(m, "url"))
			if u != "" {
				return u, nil
			}
		}
	}
	if u := generationsvc.MapString(result, "url"); u != "" {
		return u, nil
	}
	return "", errors.New("声明式视频结果没有地址")
}

// VideoTaskCreateFromDeclarativeSubmit 从声明式视频提交结果里取出上游任务 ID、状态和成片地址。
func VideoTaskCreateFromDeclarativeSubmit(out map[string]interface{}) (upstreamTaskID, status, videoURL string, progress int) {
	upstreamTaskID = generationsvc.MapString(out, "taskId")
	status = strings.ToLower(generationsvc.MapString(out, "status"))
	if status == "" {
		status = "processing"
	}
	if url, err := VideoURLFromDeclarativeResult(out); err == nil && url != "" {
		videoURL = url
		status = "completed"
		progress = 100
		return
	}
	progress = 5
	if status == "succeeded" || status == "completed" {
		status = "processing"
	}
	return
}
