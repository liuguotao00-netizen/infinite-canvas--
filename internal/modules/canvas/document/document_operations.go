package document

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"mfncanvas/internal/platform/kernel"
)

// Operation 影策同构操作（journal 增量）。
// NewConflictError 是画布域唯一的冲突构造器：reason 仅通过顶层字段输出，
// 供 document 与 service 两层共用，避免重复构造与 data.errorCode 残留。
func NewConflictError(reason kernel.ErrorReason, message string) *kernel.AppError {
	err := kernel.NewAppError(409, message)
	err.Reason = reason
	return err
}

// AllowedField 判断字段是否属于服务端接受的可写画布字段。
func AllowedField(field string) bool {
	for _, allowed := range operationFields() {
		if field == allowed {
			return true
		}
	}
	return false
}

func orderedCanvasObjects(value any) []map[string]any {
	switch typed := value.(type) {
	case nil:
		return nil
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if obj, ok := item.(map[string]any); ok && obj != nil {
				out = append(out, obj)
			}
		}
		return out
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return nil
		}
		var values []map[string]any
		if json.Unmarshal(raw, &values) != nil {
			return nil
		}
		return values
	}
}

// unmarshalCanvasObjects 直接将 JSON 数组原文反序列化为对象切片，消除旧 rawJSON + orderedCanvasObjects 的多余往返。
func unmarshalCanvasObjects(raw json.RawMessage) []map[string]any {
	if len(raw) == 0 {
		return []map[string]any{}
	}
	var values []map[string]any
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return []map[string]any{}
	}
	return values
}

func indexedCanvasObjects(value any) map[string]map[string]any {
	result := map[string]map[string]any{}
	for _, item := range orderedCanvasObjects(value) {
		if id := canvasString(item["id"]); id != "" {
			result[id] = item
		}
	}
	return result
}

func canvasString(value any) string {
	text, _ := value.(string)
	return text
}

func indexOfCanvasObject(items []map[string]any, id string) int {
	for i, item := range items {
		if canvasString(item["id"]) == id {
			return i
		}
	}
	return -1
}

func rawJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return []any{}
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return []any{}
	}
	return value
}

// JSONRawValue 把任意值编码为 JSON 原文。
func JSONRawValue(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func jsonEqual(left, right any) bool { return reflect.DeepEqual(left, right) }

func setCanvasPath(target map[string]any, path string, raw json.RawMessage) error {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return fmt.Errorf("节点字段路径无效")
	}
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	key := parts[len(parts)-1]
	if string(raw) == "null" {
		delete(current, key)
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	current[key] = value
	return nil
}

func canvasPathValue(target map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return nil, false
	}
	var current any = target
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, exists := object[part]
		if !exists {
			return nil, false
		}
		current = value
	}
	return current, true
}

func canvasExpectedValueMatches(actual any, exists bool, expected json.RawMessage) bool {
	if len(expected) == 0 {
		return true
	}
	if string(expected) == "null" {
		return !exists || actual == nil
	}
	if !exists {
		return false
	}
	var expectedValue any
	if json.Unmarshal(expected, &expectedValue) != nil {
		return false
	}
	return jsonEqual(actual, expectedValue)
}

func canvasObjectExpectedMatches(actual map[string]any, expected json.RawMessage) bool {
	if len(expected) == 0 {
		return true
	}
	var expectedValue map[string]any
	if json.Unmarshal(expected, &expectedValue) != nil {
		return false
	}
	return jsonEqual(withoutCanvasBookkeeping(actual), withoutCanvasBookkeeping(expectedValue))
}

func withoutCanvasBookkeeping(object map[string]any) map[string]any {
	result := make(map[string]any, len(object))
	for key, value := range object {
		if !isNodeBookkeepingField(key) {
			result[key] = value
		}
	}
	return result
}

func canvasPatchAlreadyApplied(node map[string]any, patch map[string]json.RawMessage, path string) bool {
	desired, ok := patch[path]
	if !ok {
		return false
	}
	actual, exists := canvasPathValue(node, path)
	return canvasExpectedValueMatches(actual, exists, desired)
}

func hasTaskIdentityFence(node map[string]any, before map[string]json.RawMessage) bool {
	raw, ok := before["metadata.taskId"]
	if !ok {
		return false
	}
	var taskID string
	if json.Unmarshal(raw, &taskID) != nil || strings.TrimSpace(taskID) == "" {
		return false
	}
	actual, exists := canvasPathValue(node, "metadata.taskId")
	currentTaskID, ok := actual.(string)
	return exists && ok && currentTaskID == taskID
}

func taskTimestampPatchIsMergeable(patch map[string]json.RawMessage, before map[string]json.RawMessage) bool {
	raw, ok := patch["metadata.taskUpdatedAt"]
	if !ok || string(raw) == "null" {
		return false
	}
	var timestamp string
	if json.Unmarshal(raw, &timestamp) != nil || strings.TrimSpace(timestamp) == "" {
		return false
	}
	if _, hasTaskIDPatch := patch["metadata.taskId"]; hasTaskIDPatch {
		return false
	}
	if _, hasWholeMetadataPatch := patch["metadata"]; hasWholeMetadataPatch {
		return false
	}
	_, hasTaskIDBefore := before["metadata.taskId"]
	return hasTaskIDBefore
}

func mergeTaskUpdatedAtMonotonically(node map[string]any, raw json.RawMessage) error {
	var incoming string
	if err := json.Unmarshal(raw, &incoming); err != nil || strings.TrimSpace(incoming) == "" {
		return fmt.Errorf("任务更新时间无效")
	}
	incomingTime, err := time.Parse(time.RFC3339Nano, incoming)
	if err != nil {
		return fmt.Errorf("任务更新时间无效")
	}
	current, exists := canvasPathValue(node, "metadata.taskUpdatedAt")
	if exists {
		currentText, ok := current.(string)
		if !ok {
			return fmt.Errorf("当前任务更新时间无效")
		}
		currentTime, err := time.Parse(time.RFC3339Nano, currentText)
		if err != nil {
			return fmt.Errorf("当前任务更新时间无效")
		}
		if !incomingTime.After(currentTime) {
			return nil
		}
	}
	return setCanvasPath(node, "metadata.taskUpdatedAt", raw)
}
