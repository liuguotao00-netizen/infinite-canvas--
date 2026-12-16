package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mfncanvas/internal/kernel"
)

// CanvasOperation 影策同构操作（journal 增量）。
type CanvasOperation struct {
	Type       string          `json:"type"`
	ID         string          `json:"id,omitempty"`
	Field      string          `json:"field,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
	BeforeValue json.RawMessage `json:"beforeValue,omitempty"`
	Node       json.RawMessage `json:"node,omitempty"`
	Connection json.RawMessage `json:"connection,omitempty"`
	Expected   json.RawMessage `json:"expected,omitempty"`
	Patch      map[string]any  `json:"patch,omitempty"`
	Before     map[string]any  `json:"before,omitempty"`
	Project    json.RawMessage `json:"project,omitempty"`
}

func applyCanvasOperationBatch(doc map[string]any, canvasID string, ops []CanvasOperation) error {
	if doc == nil {
		return kernel.NewAppError(400, "画布文档无效")
	}
	if id, _ := doc["id"].(string); strings.TrimSpace(id) != "" && id != canvasID {
		return kernel.NewAppError(400, "操作画布 ID 与路径不一致")
	}
	doc["id"] = canvasID
	for _, op := range ops {
		if err := applyOneCanvasOperation(doc, canvasID, op); err != nil {
			return err
		}
	}
	doc["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	return nil
}

func applyOneCanvasOperation(doc map[string]any, canvasID string, op CanvasOperation) error {
	switch strings.ToLower(strings.TrimSpace(op.Type)) {
	case "replace", "replace_document":
		if len(op.Project) == 0 {
			return kernel.NewAppError(400, "replace 缺少 project")
		}
		var next map[string]any
		if err := json.Unmarshal(op.Project, &next); err != nil || next == nil {
			return kernel.NewAppError(400, "replace project 无效")
		}
		if id, _ := next["id"].(string); strings.TrimSpace(id) != "" && id != canvasID {
			return kernel.NewAppError(400, "操作画布 ID 与路径不一致")
		}
		for k := range doc {
			delete(doc, k)
		}
		for k, v := range next {
			doc[k] = v
		}
		doc["id"] = canvasID
		return nil
	case "create_canvas":
		id := strings.TrimSpace(op.ID)
		if id == "" {
			id = canvasID
		}
		if id != canvasID {
			return kernel.NewAppError(400, "create_canvas id 与路径不一致")
		}
		doc["id"] = id
		if doc["createdAt"] == nil || doc["createdAt"] == "" {
			doc["createdAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		}
		for k, v := range op.Patch {
			doc[k] = v
		}
		ensureCanvasArrays(doc)
		return nil
	case "create_node":
		node, err := rawObject(op.Node)
		if err != nil {
			return kernel.NewAppError(400, "create_node 无效")
		}
		id, _ := node["id"].(string)
		if strings.TrimSpace(id) == "" {
			return kernel.NewAppError(400, "create_node 缺少 id")
		}
		nodes := canvasObjectList(doc, "nodes")
		for _, item := range nodes {
			if existingID, _ := item["id"].(string); existingID == id {
				return conflictReason("canvas_field_conflict", "节点已存在："+id)
			}
		}
		doc["nodes"] = append(nodes, node)
		return nil
	case "patch_node":
		id := strings.TrimSpace(op.ID)
		nodes := canvasObjectList(doc, "nodes")
		idx := indexByID(nodes, id)
		if idx < 0 {
			return conflictReason("canvas_object_missing", "节点不存在："+id)
		}
		if len(op.Before) > 0 {
			if err := assertBeforePaths(nodes[idx], op.Before); err != nil {
				return err
			}
		}
		applyPatchPaths(nodes[idx], op.Patch)
		doc["nodes"] = nodes
		return nil
	case "remove_node":
		id := strings.TrimSpace(op.ID)
		nodes := canvasObjectList(doc, "nodes")
		idx := indexByID(nodes, id)
		if idx < 0 {
			return conflictReason("canvas_object_missing", "节点不存在："+id)
		}
		if len(op.Expected) > 0 {
			expected, _ := rawObject(op.Expected)
			if expected != nil && !jsonEqual(nodes[idx], expected) {
				return conflictReason("canvas_field_conflict", "节点内容已变化："+id)
			}
		}
		doc["nodes"] = append(nodes[:idx], nodes[idx+1:]...)
		return nil
	case "create_connection":
		conn, err := rawObject(op.Connection)
		if err != nil {
			return kernel.NewAppError(400, "create_connection 无效")
		}
		id, _ := conn["id"].(string)
		if strings.TrimSpace(id) == "" {
			return kernel.NewAppError(400, "create_connection 缺少 id")
		}
		conns := canvasObjectList(doc, "connections")
		for _, item := range conns {
			if existingID, _ := item["id"].(string); existingID == id {
				return conflictReason("canvas_field_conflict", "连线已存在："+id)
			}
		}
		doc["connections"] = append(conns, conn)
		return nil
	case "update_connection":
		id := strings.TrimSpace(op.ID)
		conns := canvasObjectList(doc, "connections")
		idx := indexByID(conns, id)
		if idx < 0 {
			return conflictReason("canvas_object_missing", "连线不存在："+id)
		}
		if len(op.Expected) > 0 {
			expected, _ := rawObject(op.Expected)
			if expected != nil && !jsonEqual(conns[idx], expected) {
				return conflictReason("canvas_field_conflict", "连线内容已变化："+id)
			}
		}
		next, err := rawObject(op.Connection)
		if err != nil {
			return kernel.NewAppError(400, "update_connection 无效")
		}
		conns[idx] = next
		doc["connections"] = conns
		return nil
	case "remove_connection":
		id := strings.TrimSpace(op.ID)
		conns := canvasObjectList(doc, "connections")
		idx := indexByID(conns, id)
		if idx < 0 {
			return conflictReason("canvas_object_missing", "连线不存在："+id)
		}
		if len(op.Expected) > 0 {
			expected, _ := rawObject(op.Expected)
			if expected != nil && !jsonEqual(conns[idx], expected) {
				return conflictReason("canvas_field_conflict", "连线内容已变化："+id)
			}
		}
		doc["connections"] = append(conns[:idx], conns[idx+1:]...)
		return nil
	case "set_field":
		field := strings.TrimSpace(op.Field)
		if field == "" || field == "id" || field == "revision" {
			return kernel.NewAppError(400, "set_field 字段无效")
		}
		if len(op.BeforeValue) > 0 && string(op.BeforeValue) != "null" {
			var before any
			_ = json.Unmarshal(op.BeforeValue, &before)
			if !jsonEqual(doc[field], before) {
				return conflictReason("canvas_field_conflict", "字段已变化："+field)
			}
		}
		var value any
		if len(op.Value) > 0 {
			_ = json.Unmarshal(op.Value, &value)
		}
		doc[field] = value
		return nil
	default:
		return kernel.NewAppError(400, "不支持的画布操作："+op.Type)
	}
}

func conflictReason(reason, message string) error {
	err := kernel.NewAppError(409, message)
	err.Details = map[string]any{"errorCode": reason, "reason": reason}
	return err
}

func ensureCanvasArrays(doc map[string]any) {
	if _, ok := doc["nodes"]; !ok {
		doc["nodes"] = []any{}
	}
	if _, ok := doc["connections"]; !ok {
		doc["connections"] = []any{}
	}
}

func canvasObjectList(doc map[string]any, key string) []map[string]any {
	raw, ok := doc[key]
	if !ok || raw == nil {
		return []map[string]any{}
	}
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		encoded, _ := json.Marshal(raw)
		var out []map[string]any
		_ = json.Unmarshal(encoded, &out)
		if out == nil {
			return []map[string]any{}
		}
		return out
	}
}

func indexByID(items []map[string]any, id string) int {
	for i, item := range items {
		if existing, _ := item["id"].(string); existing == id {
			return i
		}
	}
	return -1
}

func rawObject(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty")
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func jsonEqual(a, b any) bool {
	left, err1 := json.Marshal(a)
	right, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	var x, y any
	_ = json.Unmarshal(left, &x)
	_ = json.Unmarshal(right, &y)
	leftNorm, _ := json.Marshal(x)
	rightNorm, _ := json.Marshal(y)
	return string(leftNorm) == string(rightNorm)
}

func assertBeforePaths(node map[string]any, before map[string]any) error {
	for path, expected := range before {
		actual := digPath(node, path)
		if !jsonEqual(actual, expected) {
			return conflictReason("canvas_field_conflict", "节点字段已变化："+path)
		}
	}
	return nil
}

func applyPatchPaths(node map[string]any, patch map[string]any) {
	for path, value := range patch {
		setPath(node, path, value)
	}
}

func digPath(root map[string]any, path string) any {
	parts := strings.Split(path, ".")
	var current any = root
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = m[part]
	}
	return current
}

func setPath(root map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := root
	for i, part := range parts {
		if i == len(parts)-1 {
			current[part] = value
			return
		}
		next, ok := current[part].(map[string]any)
		if !ok || next == nil {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
}
