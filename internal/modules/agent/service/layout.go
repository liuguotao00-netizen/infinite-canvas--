package service

import (
	"math"

	"mfncanvas/internal/shared/canvascap"
)

// Size 是节点尺寸（对齐 canvascap.BuiltinRegistry 默认规格）。
type Size struct {
	Width  float64
	Height float64
}

type Point struct {
	X float64
	Y float64
}

// LayoutNode 是布局算法需要的节点投影。
type LayoutNode struct {
	ID        string
	Type      string
	X         float64
	Y         float64
	Width     float64
	Height    float64
	Locked    bool
	GroupID   string
	BatchRoot bool
}

const (
	layoutGapX          = 72
	layoutGapY          = 72
	layoutColumns       = 3
	layoutSourceOffsetX = 96
	primaryScriptWidth  = 550
	primaryScriptHeight = 600
	groupPadding        = 48
)

// NodeSize 由 canvascap.BuiltinRegistry() 单源提供，与前端 CANVAS_NODE_REGISTRY 保持 100% 精确一致。
func NodeSize(nodeType string) Size {
	if w, h, ok := canvascap.BuiltinRegistry().DefaultSize(nodeType); ok {
		return Size{Width: w, Height: h}
	}
	w, h, _ := canvascap.BuiltinRegistry().DefaultSize("text")
	return Size{Width: w, Height: h}
}

func nodeSizeForPlacement(nodeType string, override *Size) Size {
	if override != nil && override.Width > 0 && override.Height > 0 {
		return *override
	}
	if nodeType == "text" {
		return Size{Width: primaryScriptWidth, Height: primaryScriptHeight}
	}
	return NodeSize(nodeType)
}

// NextNodeCenter 迁移前端 nextNodeCenter 布局算法：以来源节点（或画布顶层节点）最右节点为锚点，
// 按 3 列网格寻找无碰撞槽位。
func NextNodeCenter(nodes []LayoutNode, sourceIDs []string, nodeType string, sizeOverride *Size, canvasCenter Point) Point {
	spec := nodeSizeForPlacement(nodeType, sizeOverride)
	sourceSet := make(map[string]bool, len(sourceIDs))
	for _, id := range sourceIDs {
		sourceSet[id] = true
	}
	var candidates []LayoutNode
	for _, node := range nodes {
		if sourceSet[node.ID] {
			candidates = append(candidates, node)
		}
	}
	if len(candidates) == 0 {
		for _, node := range nodes {
			if node.Type == "group" || node.Type == "config" || node.Type == "director" || node.GroupID != "" {
				continue
			}
			candidates = append(candidates, node)
		}
	}
	var source *LayoutNode
	for i := range candidates {
		node := &candidates[i]
		if source == nil || node.X+node.Width > source.X+source.Width {
			source = node
		}
	}
	startX := canvasCenter.X
	startY := canvasCenter.Y
	if source != nil {
		startX = source.X + source.Width + layoutSourceOffsetX + spec.Width/2
		startY = source.Y + spec.Height/2
	}
	collides := func(x, y float64) bool {
		left, right := x-spec.Width/2, x+spec.Width/2
		top, bottom := y-spec.Height/2, y+spec.Height/2
		for _, node := range nodes {
			if left < node.X+node.Width+layoutGapX && right+layoutGapX > node.X &&
				top < node.Y+node.Height+layoutGapY && bottom+layoutGapY > node.Y {
				return true
			}
		}
		return false
	}
	maxSlots := max(30, (len(nodes)+1)*layoutColumns*2)
	for slot := 0; slot < maxSlots; slot++ {
		x := startX + float64(slot%layoutColumns)*(spec.Width+layoutGapX)
		y := startY + float64(slot/layoutColumns)*(spec.Height+layoutGapY)
		if !collides(x, y) {
			return Point{X: x, Y: y}
		}
	}
	maxY := canvasCenter.Y
	for _, node := range nodes {
		if candidate := node.Y + node.Height + layoutGapY + spec.Height/2; candidate > maxY {
			maxY = candidate
		}
	}
	return Point{X: startX, Y: maxY}
}

// GroupBounds 计算分组外框尺寸与左上角坐标。
func GroupBounds(children []LayoutNode) (x, y, width, height float64, ok bool) {
	if len(children) == 0 {
		return 0, 0, 0, 0, false
	}
	left, top := math.Inf(1), math.Inf(1)
	right, bottom := math.Inf(-1), math.Inf(-1)
	for _, node := range children {
		left = math.Min(left, node.X)
		top = math.Min(top, node.Y)
		right = math.Max(right, node.X+node.Width)
		bottom = math.Max(bottom, node.Y+node.Height)
	}
	return left - groupPadding, top - groupPadding, right - left + groupPadding*2, bottom - top + groupPadding*2, true
}
