package service

import (
	"errors"
	"reflect"
	"strings"
)

// ReverseCanvas 只接受工具真实生成的最小前后值。反向模拟整个操作组，任何依赖冲突都不返回部分结果。
func ReverseCanvas(ops, nodes, edges []map[string]any) ([]map[string]any, error) {
	conflict := errors.New("对象、字段、任务或连线已变化，无法安全撤销")
	if len(ops) == 0 || len(ops) > 500 {
		return nil, conflict
	}
	index := func(items []map[string]any) map[string]map[string]any {
		m := map[string]map[string]any{}
		for _, v := range items {
			if id, ok := v["id"].(string); ok && id != "" {
				m[id] = v
			}
		}
		return m
	}
	ns, es := index(nodes), index(edges)
	locked := func(n map[string]any) bool {
		meta, _ := n["metadata"].(map[string]any)
		return meta["status"] == "loading" || meta["status"] == "stopping" || meta["taskId"] != nil && meta["taskId"] != "" || meta["clientTaskId"] != nil && meta["clientTaskId"] != ""
	}
	inverse := make([]map[string]any, 0, len(ops))
	released := map[string]bool{}
	for k := len(ops) - 1; k >= 0; k-- {
		op := ops[k]
		id, _ := op["id"].(string)
		expected, _ := op["expected"].(map[string]any)
		switch op["type"] {
		case "patch_node":
			n := ns[id]
			patch, _ := op["patch"].(map[string]any)
			before, _ := op["before"].(map[string]any)
			if n == nil || locked(n) || len(patch) == 0 || len(patch) != len(before) {
				return nil, conflict
			}
			for path, value := range patch {
				switch path {
				case "title", "position.x", "position.y", "metadata.content", "metadata.prompt", "metadata.richText", "metadata.status", "metadata.errorDetails", "metadata.groupId":
				default:
					return nil, conflict
				}
				if _, ok := before[path]; !ok {
					return nil, conflict
				}
				var current any = n
				for _, part := range strings.Split(path, ".") {
					m, _ := current.(map[string]any)
					current = m[part]
				}
				if !reflect.DeepEqual(current, value) {
					return nil, conflict
				}
				if path == "metadata.groupId" {
					released[id] = true
				}
			}
			inverse = append(inverse, map[string]any{"type": "patch_node", "id": id, "patch": before, "before": patch})
		case "create_node":
			n, _ := op["node"].(map[string]any)
			id, _ = n["id"].(string)
			if id == "" || locked(n) || !reflect.DeepEqual(n, ns[id]) {
				return nil, conflict
			}
			for _, edge := range es {
				if edge["fromNodeId"] == id || edge["toNodeId"] == id {
					return nil, conflict
				}
			}
			for child, v := range ns {
				meta, _ := v["metadata"].(map[string]any)
				if meta["groupId"] == id && !released[child] || meta["batchRootId"] == id {
					return nil, conflict
				}
			}
			delete(ns, id)
			inverse = append(inverse, map[string]any{"type": "remove_node", "id": id, "expected": n})
		case "remove_node":
			if id == "" || expected["id"] != id || locked(expected) || ns[id] != nil || expected["type"] == "group" {
				return nil, conflict
			}
			meta, _ := expected["metadata"].(map[string]any)
			if parent, _ := meta["groupId"].(string); parent != "" && ns[parent] == nil {
				return nil, conflict
			}
			ns[id] = expected
			inverse = append(inverse, map[string]any{"type": "create_node", "node": expected})
		case "create_connection", "remove_connection":
			edge := expected
			if op["type"] == "create_connection" {
				edge, _ = op["connection"].(map[string]any)
				id, _ = edge["id"].(string)
			}
			from, _ := edge["fromNodeId"].(string)
			to, _ := edge["toNodeId"].(string)
			if id == "" || edge["id"] != id || ns[from] == nil || ns[to] == nil || locked(ns[to]) {
				return nil, conflict
			}
			if op["type"] == "create_connection" {
				if !reflect.DeepEqual(edge, es[id]) {
					return nil, conflict
				}
				delete(es, id)
				inverse = append(inverse, map[string]any{"type": "remove_connection", "id": id, "expected": edge})
			} else {
				if es[id] != nil {
					return nil, conflict
				}
				for _, v := range es {
					if v["fromNodeId"] == from && v["toNodeId"] == to {
						return nil, conflict
					}
				}
				es[id] = edge
				inverse = append(inverse, map[string]any{"type": "create_connection", "connection": edge})
			}
		default:
			return nil, conflict
		}
	}
	return inverse, nil
}
