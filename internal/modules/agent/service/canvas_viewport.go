package service

import (
	"math"

	"mfncanvas/internal/shared/canvascap"
)

func isFiniteWithinCoordLimit(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= canvascap.MaxNodeCoordLimit
}

func finiteFloat(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func canonicalNodePosition(node map[string]any) (float64, float64, bool) {
	if node == nil {
		return 0, 0, false
	}
	pos, ok := node["position"].(map[string]any)
	if !ok || pos == nil {
		return 0, 0, false
	}
	x, xOK := finiteFloat(pos["x"])
	y, yOK := finiteFloat(pos["y"])
	if !xOK || !yOK || !isFiniteWithinCoordLimit(x) || !isFiniteWithinCoordLimit(y) {
		return 0, 0, false
	}
	return x, y, true
}

// CanvasCenterFromProject 是单条媒体、画布写入与批量并发媒体共用的唯一视口中心逆变换函数：
//  1. 优先消费显式 viewport.centerX/centerY；
//  2. 仅读取规范缩放字段 viewport.k（硬切移除旧 zoom 兼容），当携带 width/height 时精确反算屏幕中心世界坐标；
//  3. 若仅含平移偏移 x/y 而无视口宽高，优先回退非 group 真实内容节点的包围盒中心；
//  4. 无内容节点时采用视口逆变换 (-x/k, -y/k)，空画布统一兜底 (0, 0)。
func CanvasCenterFromProject(raw map[string]any, nodes []map[string]any) Point {
	var viewportFallback *Point
	if raw != nil {
		if viewport, ok := raw["viewport"].(map[string]any); ok && viewport != nil {
			if cx, cxOK := finiteFloat(viewport["centerX"]); cxOK {
				if cy, cyOK := finiteFloat(viewport["centerY"]); cyOK && isFiniteWithinCoordLimit(cx) && isFiniteWithinCoordLimit(cy) {
					return Point{X: cx, Y: cy}
				}
			}
			scale, hasScale := finiteFloat(viewport["k"])
			if hasScale && scale > 0 {
				x, xOK := finiteFloat(viewport["x"])
				y, yOK := finiteFloat(viewport["y"])
				if xOK && yOK {
					vw, wOK := finiteFloat(viewport["width"])
					vh, hOK := finiteFloat(viewport["height"])
					if wOK && hOK && vw > 0 && vh > 0 {
						wx := (vw/2 - x) / scale
						wy := (vh/2 - y) / scale
						if isFiniteWithinCoordLimit(wx) && isFiniteWithinCoordLimit(wy) {
							return Point{X: wx, Y: wy}
						}
					}
					wx := -x / scale
					wy := -y / scale
					if isFiniteWithinCoordLimit(wx) && isFiniteWithinCoordLimit(wy) {
						pt := Point{X: wx, Y: wy}
						viewportFallback = &pt
					}
				}
			}
		}
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	contentCount := 0
	for _, node := range nodes {
		if node == nil {
			continue
		}
		nodeType, _ := node["type"].(string)
		if nodeType == "group" {
			continue
		}
		x, y, posOK := canonicalNodePosition(node)
		if !posOK {
			continue
		}
		w, wOK := finiteFloat(node["width"])
		h, hOK := finiteFloat(node["height"])
		def := NodeSize(nodeType)
		if !wOK || w <= 0 || !isFiniteWithinCoordLimit(w) {
			w = def.Width
		}
		if !hOK || h <= 0 || !isFiniteWithinCoordLimit(h) {
			h = def.Height
		}
		if x < minX {
			minX = x
		}
		if y < minY {
			minY = y
		}
		if x+w > maxX {
			maxX = x + w
		}
		if y+h > maxY {
			maxY = y + h
		}
		contentCount++
	}
	if contentCount > 0 {
		return Point{X: (minX + maxX) / 2, Y: (minY + maxY) / 2}
	}
	if viewportFallback != nil {
		return *viewportFallback
	}
	return Point{X: 0, Y: 0}
}
