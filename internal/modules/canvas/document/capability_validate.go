package document

import (
	"encoding/json"
	"fmt"
	"strings"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

// validateCreateNodeCapability 校验新建节点的类型与几何边界（禁止未知类型/变体伪造及超 ±1e6 坐标或非正尺寸）。
func validateCreateNodeCapability(node map[string]any) error {
	reg := canvascap.BuiltinRegistry()
	nodeType := strings.TrimSpace(canvasString(node["type"]))
	if !reg.HasType(nodeType) {
		return kernel.NewAppError(400, fmt.Sprintf("不支持的画布节点类型：%q", nodeType))
	}
	if err := validateNodeGeometryFields(node, true, true, true); err != nil {
		return kernel.NewAppError(400, err.Error())
	}
	return nil
}

// validatePatchNodePaths 校验补丁路径无原型污染段或非法连续分隔符。
func validatePatchNodePaths(keys []string) error {
	for _, key := range keys {
		if err := canvascap.ValidatePath(key); err != nil {
			return kernel.NewAppError(400, err.Error())
		}
	}
	return nil
}

// validatePatchedNodeCapability 对补丁触及的类型与几何字段执行严格边界校验（有限值、±1e6 上限与正宽高）。
func validatePatchedNodeCapability(node map[string]any, keys []string) error {
	checkType := false
	checkPos := false
	checkWidth := false
	checkHeight := false
	for _, key := range keys {
		switch {
		case key == "type":
			checkType = true
		case key == "position" || key == "position.x" || key == "position.y":
			checkPos = true
		case key == "width":
			checkWidth = true
		case key == "height":
			checkHeight = true
		}
	}
	if checkType {
		nodeType := strings.TrimSpace(canvasString(node["type"]))
		if !canvascap.BuiltinRegistry().HasType(nodeType) {
			return kernel.NewAppError(400, fmt.Sprintf("不支持的画布节点类型：%q", nodeType))
		}
	}
	if checkPos || checkWidth || checkHeight {
		if err := validateNodeGeometryFields(node, checkPos, checkWidth, checkHeight); err != nil {
			return kernel.NewAppError(400, err.Error())
		}
	}
	return nil
}

func validateNodeGeometryFields(node map[string]any, checkPos, checkWidth, checkHeight bool) error {
	if checkPos {
		if rawPos, exists := node["position"]; exists && rawPos != nil {
			pos, ok := rawPos.(map[string]any)
			if !ok {
				return fmt.Errorf("节点位置 position 必须是对象")
			}
			for _, axis := range []string{"x", "y"} {
				if rawVal, axisExists := pos[axis]; axisExists && rawVal != nil {
					v, ok := toFloat64(rawVal)
					if !ok {
						return fmt.Errorf("节点坐标 position.%s 必须为有限数值", axis)
					}
					if err := canvascap.ValidateFiniteLimit(v, canvascap.MaxNodeCoordLimit, false); err != nil {
						return fmt.Errorf("节点坐标 position.%s 无效：%w", axis, err)
					}
				}
			}
		}
	}
	if checkWidth {
		if rawW, exists := node["width"]; exists && rawW != nil {
			v, ok := toFloat64(rawW)
			if !ok {
				return fmt.Errorf("节点宽度 width 必须为有限正数")
			}
			if err := canvascap.ValidateFiniteLimit(v, canvascap.MaxNodeCoordLimit, true); err != nil {
				return fmt.Errorf("节点宽度 width 无效：%w", err)
			}
		}
	}
	if checkHeight {
		if rawH, exists := node["height"]; exists && rawH != nil {
			v, ok := toFloat64(rawH)
			if !ok {
				return fmt.Errorf("节点高度 height 必须为有限正数")
			}
			if err := canvascap.ValidateFiniteLimit(v, canvascap.MaxNodeCoordLimit, true); err != nil {
				return fmt.Errorf("节点高度 height 无效：%w", err)
			}
		}
	}
	return nil
}

// validateConnectionCapability 校验连线非自环、端点存在且满足 canvascap 连线策略矩阵。
func validateConnectionCapability(nodes []map[string]any, edge map[string]any) error {
	fromID := canvasString(edge["fromNodeId"])
	toID := canvasString(edge["toNodeId"])
	if fromID == "" || toID == "" {
		return kernel.NewAppError(400, "连线端点节点不存在")
	}
	if fromID == toID {
		return kernel.NewAppError(400, "不能连接节点自身")
	}
	fromIdx := indexOfCanvasObject(nodes, fromID)
	toIdx := indexOfCanvasObject(nodes, toID)
	if fromIdx < 0 || toIdx < 0 {
		return kernel.NewAppError(400, "连线端点节点不存在")
	}
	if err := canvascap.BuiltinRegistry().ValidateConnection(nodes[fromIdx], nodes[toIdx]); err != nil {
		return kernel.NewAppError(400, err.Error())
	}
	return nil
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
