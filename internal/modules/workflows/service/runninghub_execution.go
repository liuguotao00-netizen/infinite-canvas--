package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"encoding/json"
	"errors"
	"fmt"

	"sort"
	"strconv"
	"strings"
)

var ErrRunningHubTaskTerminal = errors.New("RunningHub 任务已终止")

// ErrRunningHubResultUncertain 表示 RunningHub 上游已返回 code == 0（已执行完成/可能已扣费），
// 但未返回产物或产物 URL 非法/无法解析；必须按 failed + uncertain 交人工核对，严禁静默退款。
var ErrRunningHubResultUncertain = errors.New("RunningHub 任务已完成但产物异常，费用待核对")

func RunningHubScalarString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	if value == nil {
		return ""
	}
	encoded, err := json.Marshal(value)
	if err == nil {
		return string(encoded)
	}
	return fmt.Sprint(value)
}

func ShouldSendRunningHubWorkflowField(workflow map[string]any, field settingsdto.WorkflowFieldMapping, encoded string) bool {
	if len(workflow) == 0 {
		return true
	}
	node, ok := workflow[strings.TrimSpace(field.NodeID)].(map[string]any)
	if !ok {
		return true
	}
	inputs, ok := node["inputs"].(map[string]any)
	if !ok {
		return true
	}
	original, exists := inputs[strings.TrimSpace(field.FieldName)]
	if exists && IsWorkflowLinkValue(original) {
		return false
	}
	if field.Source != "" || field.RandomEnabled {
		if field.SourceAutomatic != nil && !*field.SourceAutomatic {
			return true
		}
		classType := strings.ToLower(strings.TrimSpace(StringValue(node["class_type"])))
		source := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(field.Source))
		return classType != "imageresize+" || source != "size" && source != "imagesize" && source != "sizewidth" && source != "width" && source != "imagewidth" && source != "videowidth" && source != "sizeheight" && source != "height" && source != "imageheight" && source != "videoheight"
	}
	if !exists {
		return true
	}
	return encoded != RunningHubScalarString(original)
}

func RunningHubTaskID(value map[string]any) string {
	for _, item := range []any{value["data"], value} {
		if data, ok := item.(map[string]any); ok {
			for _, key := range []string{"taskId", "task_id", "taskID", "id"} {
				if text := StringValue(data[key]); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func RunningHubOutputURLs(value any) []string {
	found := []string{}
	var walk func(any)
	walk = func(raw any) {
		switch item := raw.(type) {
		case string:
			if strings.HasPrefix(item, "http://") || strings.HasPrefix(item, "https://") || strings.HasPrefix(item, "data:") || strings.HasPrefix(item, "/") && !strings.HasPrefix(item, "//") || runningHubRelativeOutputPath(item) {
				found = append(found, item)
			}
		case []any:
			for _, child := range item {
				walk(child)
			}
		case map[string]any:
			keys := make([]string, 0, len(item))
			for key := range item {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				switch strings.ToLower(strings.TrimSpace(key)) {
				case "fileurl", "file_url", "url", "downloadurl", "download_url", "src", "output", "outputs", "results", "files", "data", "images", "videos", "audio", "audios", "result":
					walk(item[key])
				}
			}
		}
	}
	walk(value)
	seen := map[string]bool{}
	unique := make([]string, 0, len(found))
	for _, item := range found {
		if !seen[item] {
			seen[item] = true
			unique = append(unique, item)
		}
	}
	return unique
}

func runningHubRelativeOutputPath(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || strings.Contains(value, "://") || strings.HasPrefix(value, "//") {
		return false
	}
	for _, segment := range strings.Split(strings.Split(value, "?")[0], "/") {
		if segment == ".." {
			return false
		}
	}
	for _, prefix := range []string{"output/", "assets/", "input/"} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".webm", ".mov", ".m4v", ".mp3", ".wav", ".ogg", ".m4a", ".flac"} {
		if strings.HasSuffix(strings.Split(value, "?")[0], suffix) {
			return true
		}
	}
	return false
}

func WorkflowMediaSource(input WorkflowRunInput, id string) (string, error) {
	if id == "mask" && input.Mask != "" {
		return input.Mask, nil
	}
	parts := strings.Split(id, ":")
	if len(parts) != 2 {
		return "", errors.New("媒体引用格式无效")
	}
	index, err := strconv.Atoi(parts[1])
	if err != nil || index < 0 {
		return "", errors.New("媒体索引无效")
	}
	var items []string
	switch parts[0] {
	case "image":
		items = input.ReferenceImages
	case "video":
		items = input.ReferenceVideos
	case "audio":
		items = input.ReferenceAudios
	default:
		return "", errors.New("媒体类型无效")
	}
	if index >= len(items) {
		return "", errors.New("媒体索引超出素材数量")
	}
	return items[index], nil
}

func WorkflowExtension(mimeType string) string {
	switch strings.ToLower(mimeType) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "video/mp4":
		return ".mp4"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	default:
		return ".bin"
	}
}
