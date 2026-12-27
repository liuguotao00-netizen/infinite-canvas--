package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// ValidateCanvasOperations 校验审批冻结的操作在当前画布上仍然安全：只比较操作实际触及的字段/对象。
// 无关节点、坐标或聊天变化不会使审批失效；目标字段已变化则返回错误，要求重新预览和确认。
func ValidateCanvasOperations(ops, nodes, edges []map[string]any) error {
	ns := canvasObjectIndex(nodes)
	es := canvasObjectIndex(edges)
	for _, op := range ops {
		kind, _ := op["type"].(string)
		id, _ := op["id"].(string)
		switch kind {
		case "create_node":
			node, _ := op["node"].(map[string]any)
			nodeID := canvasID(node)
			if nodeID == "" {
				return errors.New("创建节点缺少 ID")
			}
			if existing, ok := ns[nodeID]; ok && !reflect.DeepEqual(existing, node) {
				return fmt.Errorf("节点 %s 已存在且内容不同", nodeID)
			}
			ns[nodeID] = node
		case "patch_node":
			node := ns[id]
			if node == nil {
				return fmt.Errorf("节点 %s 已不存在", id)
			}
			node = cloneValidationMap(node)
			ns[id] = node
			patch, _ := op["patch"].(map[string]any)
			before, _ := op["before"].(map[string]any)
			if len(patch) == 0 || len(patch) != len(before) {
				return fmt.Errorf("节点 %s 缺少字段基线", id)
			}
			for path, value := range patch {
				expected, ok := before[path]
				if !ok {
					return fmt.Errorf("节点 %s 缺少字段 %s 的前值", id, path)
				}
				current, exists := canvasPath(node, path)
				if !reflect.DeepEqual(current, expected) && !(exists && reflect.DeepEqual(current, value)) {
					return fmt.Errorf("节点 %s 的字段 %s 已变化", id, path)
				}
			}
			for path, value := range patch {
				setCanvasPathForValidation(node, path, value)
			}
		case "remove_node":
			node := ns[id]
			if node == nil {
				return fmt.Errorf("节点 %s 已不存在", id)
			}
			expected, _ := op["expected"].(map[string]any)
			if len(expected) == 0 || !reflect.DeepEqual(node, expected) {
				return fmt.Errorf("节点 %s 已被修改，不能按原审批删除", id)
			}
			delete(ns, id)
		case "create_connection":
			edge, _ := op["connection"].(map[string]any)
			edgeID := canvasID(edge)
			from, _ := edge["fromNodeId"].(string)
			to, _ := edge["toNodeId"].(string)
			if edgeID == "" || from == "" || to == "" || ns[from] == nil || ns[to] == nil {
				return errors.New("连线端点或 ID 已变化")
			}
			if existing, ok := es[edgeID]; ok && !reflect.DeepEqual(existing, edge) {
				return fmt.Errorf("连线 %s 已存在且内容不同", edgeID)
			}
			es[edgeID] = edge
		case "remove_connection":
			edge := es[id]
			if edge == nil {
				return fmt.Errorf("连线 %s 已不存在", id)
			}
			expected, _ := op["expected"].(map[string]any)
			if len(expected) == 0 || !reflect.DeepEqual(edge, expected) {
				return fmt.Errorf("连线 %s 已被修改", id)
			}
			delete(es, id)
		case "update_connection":
			edge := es[id]
			if edge == nil {
				return fmt.Errorf("连线 %s 已不存在", id)
			}
			expected, _ := op["expected"].(map[string]any)
			next, _ := op["connection"].(map[string]any)
			if len(expected) == 0 || (!reflect.DeepEqual(edge, expected) && !reflect.DeepEqual(edge, next)) {
				return fmt.Errorf("连线 %s 已被修改", id)
			}
			es[id] = next
		default:
			return fmt.Errorf("未知操作类型 %s", kind)
		}
	}
	return nil
}

func cloneValidationMap(in map[string]any) map[string]any {
	raw, err := json.Marshal(in)
	if err != nil {
		return in
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return in
	}
	return out
}

func setCanvasPathForValidation(target map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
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
	if value == nil {
		delete(current, key)
		return
	}
	current[key] = value
}

// CanvasOperationsApplied 判断一个可能已提交但响应丢失的操作组是否已体现在当前画布上。
func CanvasOperationsApplied(ops, nodes, edges []map[string]any) bool {
	ns := canvasObjectIndex(nodes)
	es := canvasObjectIndex(edges)
	for _, op := range ops {
		kind, _ := op["type"].(string)
		id, _ := op["id"].(string)
		switch kind {
		case "create_node":
			node, _ := op["node"].(map[string]any)
			current := ns[canvasID(node)]
			if current == nil || !reflect.DeepEqual(current, node) {
				return false
			}
		case "patch_node":
			node := ns[id]
			patch, _ := op["patch"].(map[string]any)
			if node == nil || len(patch) == 0 {
				return false
			}
			for path, value := range patch {
				current, exists := canvasPath(node, path)
				if value == nil {
					if exists && current != nil {
						return false
					}
				} else if !reflect.DeepEqual(current, value) {
					return false
				}
			}
		case "remove_node":
			if ns[id] != nil {
				return false
			}
		case "create_connection":
			edge, _ := op["connection"].(map[string]any)
			if !reflect.DeepEqual(es[canvasID(edge)], edge) {
				return false
			}
		case "remove_connection":
			if es[id] != nil {
				return false
			}
		case "update_connection":
			edge, _ := op["connection"].(map[string]any)
			if !reflect.DeepEqual(es[id], edge) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func canvasObjectIndex(items []map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(items))
	for _, item := range items {
		if id := canvasID(item); id != "" {
			out[id] = item
		}
	}
	return out
}

func canvasID(item map[string]any) string {
	value, _ := item["id"].(string)
	return strings.TrimSpace(value)
}

func canvasPath(target map[string]any, path string) (any, bool) {
	var current any = target
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := object[part]
		if !exists {
			return nil, false
		}
		current = next
	}
	return current, true
}
