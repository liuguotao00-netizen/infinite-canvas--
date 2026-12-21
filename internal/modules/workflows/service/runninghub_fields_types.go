package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func normalizeManagementFieldName(value string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.TrimSpace(value)))
}

func IsManagementSeedField(value string) bool {
	key := normalizeManagementFieldName(value)
	return key == "seed" || strings.HasSuffix(key, "seed") || strings.Contains(key, "noiseseed")
}

func managementWorkflowFieldType(name string, value any, classType string) string {
	key := normalizeManagementFieldName(name)
	classKey := normalizeManagementFieldName(classType)
	if strings.Contains(key, "mask") {
		return "IMAGE"
	}
	if strings.Contains(classKey, "loadimage") && (key == "file" || key == "path") {
		return "IMAGE"
	}
	if strings.Contains(classKey, "loadvideo") && (key == "file" || key == "path") {
		return "VIDEO"
	}
	if strings.Contains(classKey, "loadaudio") && (key == "file" || key == "path") {
		return "AUDIO"
	}
	if source := workflowNamedDynamicSource(name, ""); source != "" && source != "mask" {
		return managementScalarFieldType(value)
	}
	switch value.(type) {
	case bool:
		return "BOOLEAN"
	case float64, int, int64:
		return "NUMBER"
	}
	if managementMediaFieldName(key, "image") {
		return "IMAGE"
	}
	if managementMediaFieldName(key, "video") {
		return "VIDEO"
	}
	if managementMediaFieldName(key, "audio") {
		return "AUDIO"
	}
	// RunningHub 的部分自定义节点不会把素材字段命名为 image/video/audio，
	// 但默认值仍是带扩展名的输入文件；与参考项目一致，使用文件类型补充识别。
	if mediaType := managementMediaValueType(value); mediaType != "" {
		return mediaType
	}
	return "TEXT"
}

func managementMediaValueType(value any) string {
	switch items := value.(type) {
	case []any:
		if len(items) == 0 {
			return ""
		}
		value = items[0]
	case []string:
		if len(items) == 0 {
			return ""
		}
		value = items[0]
	}
	text := strings.ToLower(strings.TrimSpace(StringValue(value)))
	if text == "" {
		return ""
	}
	if index := strings.IndexAny(text, "?#"); index >= 0 {
		text = text[:index]
	}
	for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".avif"} {
		if strings.HasSuffix(text, suffix) {
			return "IMAGE"
		}
	}
	for _, suffix := range []string{".mp4", ".webm", ".mov", ".m4v", ".mkv"} {
		if strings.HasSuffix(text, suffix) {
			return "VIDEO"
		}
	}
	for _, suffix := range []string{".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac"} {
		if strings.HasSuffix(text, suffix) {
			return "AUDIO"
		}
	}
	return ""
}

func managementScalarFieldType(value any) string {
	switch value.(type) {
	case bool:
		return "BOOLEAN"
	case float32, float64, int, int32, int64:
		return "NUMBER"
	default:
		return "TEXT"
	}
}

func managementMediaFieldName(key string, mediaType string) bool {
	if key == mediaType {
		return true
	}
	prefixes := []string{"input", "reference", "ref", "source", "init", "start", "end", "first", "last", "control", "controlnet", "style", "subject"}
	for _, prefix := range prefixes {
		if key == prefix+mediaType {
			return true
		}
	}
	for _, suffix := range []string{"file", "path", "filename", "upload"} {
		if key == mediaType+suffix {
			return true
		}
	}
	if mediaType == "image" {
		return key == "firstframe" || key == "lastframe" || key == "startframe" || key == "endframe"
	}
	return false
}

func runningHubPromptFallback(workflow map[string]interface{}, prompt string) []map[string]any {
	if strings.TrimSpace(prompt) == "" || len(workflow) == 0 {
		return nil
	}
	bestNodeID := ""
	bestFieldName := ""
	bestScore := -1000
	nodeIDs := make([]string, 0, len(workflow))
	for nodeID := range workflow {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Slice(nodeIDs, func(i, j int) bool { return managementNodeIDLess(nodeIDs[i], nodeIDs[j]) })
	for _, nodeID := range nodeIDs {
		node, ok := workflow[nodeID].(map[string]interface{})
		if !ok {
			continue
		}
		inputs, ok := node["inputs"].(map[string]interface{})
		if !ok {
			continue
		}
		fieldNames := make([]string, 0, len(inputs))
		for fieldName := range inputs {
			fieldNames = append(fieldNames, fieldName)
		}
		sort.Strings(fieldNames)
		classType := strings.ToLower(strings.TrimSpace(fmt.Sprint(node["class_type"])))
		metaTitle := strings.ToLower(strings.TrimSpace(fmt.Sprint(workflowNodeMetaTitle(node))))
		for _, fieldName := range fieldNames {
			if !isWorkflowPromptCandidate(fieldName, classType, metaTitle) {
				continue
			}
			if IsWorkflowLinkValue(inputs[fieldName]) {
				continue
			}
			score := workflowPromptCandidateScore(fieldName, classType, metaTitle)
			if bestNodeID == "" || score > bestScore {
				bestNodeID = nodeID
				bestFieldName = fieldName
				bestScore = score
			}
		}
	}
	if bestNodeID != "" {
		return []map[string]any{{"nodeId": bestNodeID, "fieldName": bestFieldName, "fieldValue": prompt}}
	}
	return nil
}

func workflowPromptCandidateScore(fieldName string, classType string, metaTitle string) int {
	descriptor := strings.ToLower(strings.TrimSpace(fieldName + " " + metaTitle))
	score := 0
	for _, marker := range []string{"negative", "neg prompt", "负面", "反向", "负向"} {
		if strings.Contains(descriptor, marker) {
			score -= 100
			break
		}
	}
	for _, marker := range []string{"positive", "正面", "正向"} {
		if strings.Contains(descriptor, marker) {
			score += 20
			break
		}
	}
	if strings.Contains(classType, "cliptextencode") {
		score += 5
	}
	if isWorkflowPromptFieldName(fieldName) {
		score += 2
	}
	return score
}

func IsWorkflowLinkValue(value interface{}) bool {
	items, ok := value.([]interface{})
	return ok && len(items) == 2 && fmt.Sprint(items[0]) != "" && isIntegerLike(items[1])
}

func isIntegerLike(value interface{}) bool {
	switch item := value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float64:
		return item == float64(int(item))
	case json.Number:
		_, err := strconv.Atoi(string(item))
		return err == nil
	default:
		return false
	}
}

func isWorkflowPromptFieldName(value string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.TrimSpace(value)))
	switch normalized {
	case "text", "prompt", "positiveprompt", "positive", "caption", "description":
		return true
	default:
		return false
	}
}

func isWorkflowPromptCandidate(fieldName string, classType string, metaTitle string) bool {
	if isWorkflowPromptFieldName(fieldName) {
		return true
	}
	normalizedField := strings.ToLower(strings.TrimSpace(fieldName))
	if normalizedField != "value" {
		return false
	}
	return strings.Contains(classType, "text") || strings.Contains(classType, "string") || strings.Contains(classType, "prompt") || strings.Contains(metaTitle, "text") || strings.Contains(metaTitle, "prompt") || strings.Contains(metaTitle, "提示词") || strings.Contains(metaTitle, "文本")
}

func workflowNodeMetaTitle(node map[string]interface{}) string {
	meta, _ := node["_meta"].(map[string]interface{})
	return fmt.Sprint(meta["title"])
}

func StringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
