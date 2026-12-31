package service

import (
	"encoding/json"
	"math"
	"strings"
)

func newCanvasEdge(fromID, toID string) map[string]any {
	return map[string]any{
		"id":              NewPrefixedID("conn_"),
		"fromNodeId":      fromID,
		"toNodeId":        toID,
		"fromAnchorRatio": 0.5,
		"toAnchorRatio":   0.5,
	}
}

func connectionEndpoints(m map[string]any) (string, string) {
	from := firstNonEmptyStr(strVal(m["fromNodeId"]), strVal(m["from"]), strVal(m["source"]))
	to := firstNonEmptyStr(strVal(m["toNodeId"]), strVal(m["to"]), strVal(m["target"]))
	return strings.TrimSpace(from), strings.TrimSpace(to)
}

func normalizeConnectionsForRead(conns []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(conns))
	for _, c := range conns {
		fromID, toID := connectionEndpoints(c)
		if fromID == "" || toID == "" {
			continue
		}
		c["fromNodeId"] = fromID
		c["toNodeId"] = toID
		out = append(out, c)
	}
	return out
}

func edgeExists(conns []map[string]any, fromID, toID string) bool {
	for _, c := range conns {
		f, t := connectionEndpoints(c)
		if f == fromID && t == toID {
			return true
		}
	}
	return false
}

func findNodeByID(nodes []map[string]any, id string) map[string]any {
	for _, n := range nodes {
		if strVal(n["id"]) == id {
			return n
		}
	}
	return nil
}

func cloneObjectSlice(v any) []map[string]any {
	switch typed := v.(type) {
	case []map[string]any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if cloned, err := deepCloneMap(item); err == nil {
				out = append(out, cloned)
			}
		}
		return out
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if m, ok := item.(map[string]any); ok {
				if cloned, err := deepCloneMap(m); err == nil {
					out = append(out, cloned)
				}
			}
		}
		return out
	default:
		return []map[string]any{}
	}
}

func deepCloneMap(src map[string]any) (map[string]any, error) {
	if src == nil {
		return map[string]any{}, nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return nil, err
	}
	var dst map[string]any
	if err := json.Unmarshal(raw, &dst); err != nil {
		return nil, err
	}
	if dst == nil {
		dst = map[string]any{}
	}
	return dst, nil
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func numVal(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
