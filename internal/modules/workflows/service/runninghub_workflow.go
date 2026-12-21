package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"encoding/json"
	"errors"
	"fmt"

	"net/url"
	"strconv"
	"strings"
)

type RunningHubInspectInput struct {
	BaseURL    string `json:"baseUrl"`
	APIKey     string `json:"apiKey"`
	Kind       string `json:"kind"`
	WorkflowID string `json:"workflowId"`
	Title      string `json:"title"`
	Capability string `json:"capability"`
}

func RunningHubBaseURL(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		value = "https://www.runninghub.cn"
	}
	value = strings.TrimRight(strings.TrimSpace(value), "/")
	for _, suffix := range []string{"/openapi/v2", "/openapi"} {
		if strings.HasSuffix(strings.ToLower(value), suffix) {
			value = value[:len(value)-len(suffix)]
			break
		}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("RunningHub Base URL 格式错误")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func RunningHubResponseCode(payload map[string]any) (int, bool) {
	if payload == nil {
		return 0, false
	}
	topCode, topValid := RunningHubDirectCode(payload)
	if nested, ok := payload["data"].(map[string]interface{}); ok {
		if nestedCode, nestedValid := RunningHubResponseCode(nested); nestedValid {
			// 有些网关把 HTTP 成功包装成顶层 code=0，同时把真实任务状态放在
			// data.code/status；真实任务状态优先，避免把排队任务误判成完成。
			if !topValid || topCode == 0 || nestedCode != 0 {
				return nestedCode, true
			}
		}
	}
	return topCode, topValid
}

func RunningHubDirectCode(payload map[string]any) (int, bool) {
	primaryCode := 0
	primaryValid := false
	for _, key := range []string{"code", "statusCode", "status_code"} {
		if value, ok := payload[key]; ok {
			if code, valid := runningHubCode(value); valid {
				if (key == "statusCode" || key == "status_code") && code >= 200 && code < 300 {
					code = 0
				}
				primaryCode, primaryValid = code, true
				break
			}
		}
	}
	for _, key := range []string{"status", "state", "taskStatus", "task_status"} {
		if code, valid := runningHubStatusCode(payload[key]); valid {
			if !primaryValid || primaryCode == 0 || code != 0 {
				return code, true
			}
			break
		}
	}
	if primaryValid {
		return primaryCode, true
	}
	// errorCode=0 通常只是“无错误”标记，不能覆盖 data.status=running。
	for _, key := range []string{"errorCode", "error_code"} {
		if value, ok := payload[key]; ok {
			if code, valid := runningHubCode(value); valid && code != 0 {
				return code, true
			}
		}
	}
	return 0, false
}

func runningHubStatusCode(value interface{}) (int, bool) {
	text := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	if text == "" || text == "<nil>" {
		return 0, false
	}
	if numeric, ok := runningHubCode(text); ok {
		switch numeric {
		case 0, 804, 813, 805, 806:
			return numeric, true
		}
	}
	text = strings.NewReplacer("_", "", "-", "", " ", "").Replace(text)
	switch text {
	case "success", "succeeded", "complete", "completed", "done", "finished", "finish", "3":
		return 0, true
	case "queued", "queue", "pending", "waiting", "created", "submitted":
		return 813, true
	case "running", "processing", "executing", "inprogress", "started", "working", "1", "2":
		return 804, true
	case "failed", "failure", "error", "rejected", "cancelled", "canceled", "expired", "aborted", "4", "5":
		return 805, true
	default:
		return 0, false
	}
}

func runningHubCode(value interface{}) (int, bool) {
	switch item := value.(type) {
	case int:
		if item < 0 {
			return 0, false
		}
		return item, true
	case int64:
		if item < 0 {
			return 0, false
		}
		return int(item), true
	case float64:
		code := int(item)
		if item < 0 || float64(code) != item {
			return 0, false
		}
		return code, true
	case json.Number:
		code, err := strconv.Atoi(string(item))
		return code, err == nil && code >= 0
	case string:
		code, err := strconv.Atoi(strings.TrimSpace(item))
		return code, err == nil && code >= 0
	default:
		return 0, false
	}
}

func RunningHubResponseMessage(value map[string]any) string {
	for _, key := range []string{"msg", "message", "error", "failReason", "failedReason", "errorMessage"} {
		if text := strings.TrimSpace(fmt.Sprint(value[key])); text != "" && text != "<nil>" {
			return text
		}
	}
	if nested, ok := value["data"].(map[string]any); ok {
		return RunningHubResponseMessage(nested)
	}
	return "上游拒绝请求"
}

func RunningHubAppFields(raw any, capability string) []settingsdto.WorkflowFieldMapping {
	encoded, _ := json.Marshal(NormalizeManagementAppFields(raw, capability))
	var fields []settingsdto.WorkflowFieldMapping
	_ = json.Unmarshal(encoded, &fields)
	return fields
}

func DiscoverWorkflowFields(workflow map[string]any, capability string) []settingsdto.WorkflowFieldMapping {
	encoded, _ := json.Marshal(CollectManagementWorkflowFields(workflow, capability))
	var fields []settingsdto.WorkflowFieldMapping
	_ = json.Unmarshal(encoded, &fields)
	return fields
}
