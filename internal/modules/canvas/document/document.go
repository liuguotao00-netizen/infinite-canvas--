package document

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"mfncanvas/internal/platform/kernel"
)

// Operation 影策同构操作（journal 增量）。
type Operation struct {
	Type        string                     `json:"type"`
	ID          string                     `json:"id,omitempty"`
	Field       string                     `json:"field,omitempty"`
	Value       json.RawMessage            `json:"value,omitempty"`
	BeforeValue json.RawMessage            `json:"beforeValue,omitempty"`
	Node        json.RawMessage            `json:"node,omitempty"`
	Connection  json.RawMessage            `json:"connection,omitempty"`
	Expected    json.RawMessage            `json:"expected,omitempty"`
	Patch       map[string]json.RawMessage `json:"patch,omitempty"`
	Before      map[string]json.RawMessage `json:"before,omitempty"`
	Project     json.RawMessage            `json:"project,omitempty"`
}

// operationFields 返回允许通过 set_field/create_canvas 写入的白名单字段，
// 是服务端与前端增量协议的唯一字段清单；viewport 一并保存以支持多端恢复视角。
func operationFields() []string {
	return []string{
		"title", "chatSessions", "activeChatId", "agentConfig", "backgroundMode",
		"showImageInfo", "sidePanel", "agentPanel", "autoTitlePending", "pendingAgentRequest",
		"viewport",
	}
}

// optionalOperationField 标记字段允许缺省 value/beforeValue（按 null 处理）。
func optionalOperationField(field string) bool {
	switch field {
	case "agentConfig", "sidePanel", "agentPanel", "autoTitlePending", "pendingAgentRequest":
		return true
	default:
		return false
	}
}

// isNodeBookkeepingField 标记节点顶层簿记字段，不参与冲突基线比较。
func isNodeBookkeepingField(field string) bool {
	return field == "updatedAt"
}

// DiffDocuments 把完整文档变成对象级操作。已有节点按叶子路径打补丁，
// 并发写入才能合并互不相关的字段，而不是整节点覆盖。
func DiffDocuments(before, after map[string]any) []Operation {
	operations := make([]Operation, 0)
	beforeNodes := indexedCanvasObjects(before["nodes"])
	afterNodes := indexedCanvasObjects(after["nodes"])
	for _, node := range orderedCanvasObjects(after["nodes"]) {
		id := canvasString(node["id"])
		previous, exists := beforeNodes[id]
		if !exists {
			operations = append(operations, Operation{Type: "create_node", Node: JSONRawValue(node)})
			continue
		}
		patch, previousValues := diffObject(previous, node, "")
		if len(patch) > 0 {
			operations = append(operations, Operation{Type: "patch_node", ID: id, Patch: patch, Before: previousValues})
		}
	}
	for _, node := range orderedCanvasObjects(before["nodes"]) {
		id := canvasString(node["id"])
		if _, exists := afterNodes[id]; !exists {
			operations = append(operations, Operation{Type: "remove_node", ID: id, Expected: JSONRawValue(node)})
		}
	}
	beforeEdges := indexedCanvasObjects(before["connections"])
	afterEdges := indexedCanvasObjects(after["connections"])
	for _, edge := range orderedCanvasObjects(after["connections"]) {
		id := canvasString(edge["id"])
		if previous, exists := beforeEdges[id]; !exists {
			operations = append(operations, Operation{Type: "create_connection", Connection: JSONRawValue(edge)})
		} else if !jsonEqual(previous, edge) {
			operations = append(operations, Operation{Type: "update_connection", ID: id, Connection: JSONRawValue(edge), Expected: JSONRawValue(previous)})
		}
	}
	for _, edge := range orderedCanvasObjects(before["connections"]) {
		id := canvasString(edge["id"])
		if _, exists := afterEdges[id]; !exists {
			operations = append(operations, Operation{Type: "remove_connection", ID: id, Expected: JSONRawValue(edge)})
		}
	}
	for _, field := range operationFields() {
		if !jsonEqual(before[field], after[field]) {
			operations = append(operations, Operation{
				Type:        "set_field",
				Field:       field,
				Value:       JSONRawValue(after[field]),
				BeforeValue: JSONRawValue(before[field]),
			})
		}
	}
	return operations
}

func diffObject(before, after map[string]any, prefix string) (map[string]json.RawMessage, map[string]json.RawMessage) {
	patch, previous := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		oldValue, oldExists := before[key]
		newValue, newExists := after[key]
		if oldExists && newExists {
			oldObject, oldOK := oldValue.(map[string]any)
			newObject, newOK := newValue.(map[string]any)
			if oldOK && newOK {
				nested, nestedBefore := diffObject(oldObject, newObject, path)
				for k, v := range nested {
					patch[k] = v
				}
				for k, v := range nestedBefore {
					previous[k] = v
				}
				continue
			}
			if jsonEqual(oldValue, newValue) {
				continue
			}
		}
		if oldExists {
			previous[path] = JSONRawValue(oldValue)
		} else {
			previous[path] = json.RawMessage("null")
		}
		if newExists {
			patch[path] = JSONRawValue(newValue)
		} else {
			patch[path] = json.RawMessage("null")
		}
	}
	return patch, previous
}

// ApplyOperations 按顺序应用操作到文档 payload。所有校验均为原子语义：
// 返回错误时调用方不得落库；幂等重放和字段基线冲突都会在此处按统一契约处理。
func ApplyOperations(payload map[string]json.RawMessage, operations []Operation) error {
	nodes := orderedCanvasObjects(rawJSON(payload["nodes"]))
	connections := orderedCanvasObjects(rawJSON(payload["connections"]))
	for _, op := range operations {
		switch op.Type {
		case "create_node":
			var node map[string]any
			if err := json.Unmarshal(op.Node, &node); err != nil || canvasString(node["id"]) == "" {
				return kernel.NewAppError(400, "create_node 缺少有效节点")
			}
			id := canvasString(node["id"])
			if index := indexOfCanvasObject(nodes, id); index >= 0 {
				if canvasObjectExpectedMatches(nodes[index], op.Node) {
					continue
				}
				return NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 已存在，显式新增不能覆盖已有节点", id))
			}
			nodes = append(nodes, node)
		case "patch_node":
			if strings.TrimSpace(op.ID) == "" {
				return kernel.NewAppError(400, "节点补丁缺少 ID")
			}
			if len(op.Patch) == 0 || len(op.Before) == 0 {
				return kernel.NewAppError(400, "节点补丁缺少字段基线")
			}
			index := indexOfCanvasObject(nodes, op.ID)
			if index < 0 {
				return NewConflictError(kernel.ReasonCanvasObjectMissing, fmt.Sprintf("节点 %q 已删除，迟到更新未应用", op.ID))
			}
			mergeTaskTimestamp := hasTaskIdentityFence(nodes[index], op.Before) && taskTimestampPatchIsMergeable(op.Patch, op.Before)
			for path, expected := range op.Before {
				if path == "id" {
					return kernel.NewAppError(400, "节点 ID 不可修改")
				}
				if isNodeBookkeepingField(path) {
					continue
				}
				if path == "metadata.taskUpdatedAt" && mergeTaskTimestamp {
					continue
				}
				actual, exists := canvasPathValue(nodes[index], path)
				if !canvasExpectedValueMatches(actual, exists, expected) {
					if canvasPatchAlreadyApplied(nodes[index], op.Patch, path) {
						continue
					}
					return NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 的字段 %q 已被其他写入修改", op.ID, path))
				}
			}
			keys := make([]string, 0, len(op.Patch))
			for key := range op.Patch {
				if key == "id" {
					return kernel.NewAppError(400, "节点 ID 不可修改")
				}
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, path := range keys {
				if path == "metadata.taskUpdatedAt" && mergeTaskTimestamp {
					if err := mergeTaskUpdatedAtMonotonically(nodes[index], op.Patch[path]); err != nil {
						return kernel.NewAppError(400, err.Error())
					}
					continue
				}
				if err := setCanvasPath(nodes[index], path, op.Patch[path]); err != nil {
					return kernel.NewAppError(400, err.Error())
				}
			}
		case "remove_node":
			if strings.TrimSpace(op.ID) == "" {
				return kernel.NewAppError(400, "删除节点缺少 ID")
			}
			if len(op.Expected) == 0 {
				return kernel.NewAppError(400, "删除节点缺少对象基线")
			}
			index := indexOfCanvasObject(nodes, op.ID)
			if index < 0 {
				continue
			}
			if !canvasObjectExpectedMatches(nodes[index], op.Expected) {
				return NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 已被其他写入修改，拒绝删除", op.ID))
			}
			nodes = append(nodes[:index], nodes[index+1:]...)
			next := connections[:0]
			for _, edge := range connections {
				if canvasString(edge["fromNodeId"]) != op.ID && canvasString(edge["toNodeId"]) != op.ID {
					next = append(next, edge)
				}
			}
			connections = next
		case "create_connection":
			var edge map[string]any
			if err := json.Unmarshal(op.Connection, &edge); err != nil || canvasString(edge["id"]) == "" {
				return kernel.NewAppError(400, "create_connection 无效")
			}
			fromID := canvasString(edge["fromNodeId"])
			toID := canvasString(edge["toNodeId"])
			if fromID == "" || toID == "" || indexOfCanvasObject(nodes, fromID) < 0 || indexOfCanvasObject(nodes, toID) < 0 {
				return kernel.NewAppError(400, "连线端点节点不存在")
			}
			id := canvasString(edge["id"])
			if index := indexOfCanvasObject(connections, id); index >= 0 {
				if canvasObjectExpectedMatches(connections[index], op.Connection) {
					continue
				}
				return NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("连线 %q 已存在，显式新增不能覆盖已有连线", id))
			}
			connections = append(connections, edge)
		case "update_connection":
			var edge map[string]any
			if err := json.Unmarshal(op.Connection, &edge); err != nil || canvasString(edge["id"]) == "" {
				return kernel.NewAppError(400, "update_connection 无效")
			}
			if strings.TrimSpace(op.ID) == "" || op.ID != canvasString(edge["id"]) {
				return kernel.NewAppError(400, "连线操作 ID 与对象 ID 不一致")
			}
			if len(op.Expected) == 0 {
				return kernel.NewAppError(400, "连线更新缺少对象基线")
			}
			fromID := canvasString(edge["fromNodeId"])
			toID := canvasString(edge["toNodeId"])
			if fromID == "" || toID == "" || indexOfCanvasObject(nodes, fromID) < 0 || indexOfCanvasObject(nodes, toID) < 0 {
				return kernel.NewAppError(400, "连线端点节点不存在")
			}
			index := indexOfCanvasObject(connections, op.ID)
			if index < 0 {
				return NewConflictError(kernel.ReasonCanvasObjectMissing, "连线不存在："+op.ID)
			}
			if !canvasObjectExpectedMatches(connections[index], op.Expected) && !canvasObjectExpectedMatches(connections[index], op.Connection) {
				return NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("连线 %q 已被其他写入修改，拒绝覆盖", op.ID))
			}
			connections[index] = edge
		case "remove_connection":
			if strings.TrimSpace(op.ID) == "" {
				return kernel.NewAppError(400, "删除连线缺少 ID")
			}
			if len(op.Expected) == 0 {
				return kernel.NewAppError(400, "删除连线缺少对象基线")
			}
			index := indexOfCanvasObject(connections, op.ID)
			if index < 0 {
				continue
			}
			if !canvasObjectExpectedMatches(connections[index], op.Expected) {
				return NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("连线 %q 已被其他写入修改，拒绝删除", op.ID))
			}
			connections = append(connections[:index], connections[index+1:]...)
		case "set_field":
			if !AllowedField(op.Field) {
				return kernel.NewAppError(400, "不支持的画布字段操作："+op.Field)
			}
			value := op.Value
			if len(value) == 0 {
				if !optionalOperationField(op.Field) {
					return kernel.NewAppError(400, "画布字段操作缺少 value："+op.Field)
				}
				value = json.RawMessage("null")
			}
			beforeValue := op.BeforeValue
			if len(beforeValue) == 0 {
				if !optionalOperationField(op.Field) {
					return kernel.NewAppError(400, "画布字段操作缺少 beforeValue："+op.Field)
				}
				beforeValue = json.RawMessage("null")
			}
			current, exists := rawJSON(payload[op.Field]), payload[op.Field] != nil
			if !canvasExpectedValueMatches(current, exists, beforeValue) && !canvasExpectedValueMatches(current, exists, value) {
				return NewConflictError(kernel.ReasonCanvasFieldConflict, "字段已变化："+op.Field)
			}
			if string(value) == "null" {
				delete(payload, op.Field)
			} else {
				payload[op.Field] = append(json.RawMessage(nil), value...)
			}
		default:
			return kernel.NewAppError(400, "不支持的画布操作："+op.Type)
		}
	}
	payload["nodes"], _ = json.Marshal(nodes)
	payload["connections"], _ = json.Marshal(connections)
	return nil
}
