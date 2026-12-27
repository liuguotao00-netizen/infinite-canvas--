package service

import "math"

// Size 是节点尺寸（对齐前端 getNodeSpec 默认规格）。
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

// NodeSize 与 web/src/features/canvas/workspace/constants.ts 的 NODE_DEFAULT_SIZE 保持一致。
func NodeSize(nodeType string) Size {
	switch nodeType {
	case "image", "panorama":
		return Size{Width: 420, Height: 236}
	case "text":
		return Size{Width: 340, Height: 240}
	case "config":
		return Size{Width: 440, Height: 240}
	case "video":
		return Size{Width: 420, Height: 236}
	case "audio":
		return Size{Width: 340, Height: 160}
	case "director":
		return Size{Width: 360, Height: 320}
	case "group":
		return Size{Width: 760, Height: 480}
	default:
		return Size{Width: 340, Height: 240}
	}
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

// PositionChange 是 arrange_nodes 的节点位置变更。
type PositionChange struct {
	NodeID string
	X      float64
	Y      float64
}

// ArrangeNodes 迁移前端 arrange_nodes：4 列网格排列目标节点，组内未显式指定的子节点跟随组平移。
func ArrangeNodes(nodes []LayoutNode, requestedIDs []string) []PositionChange {
	byID := make(map[string]LayoutNode, len(nodes))
	for _, node := range nodes {
		byID[node.ID] = node
	}
	var targets []LayoutNode
	if len(requestedIDs) > 0 {
		for _, id := range requestedIDs {
			if node, ok := byID[id]; ok {
				targets = append(targets, node)
			}
		}
	} else {
		for _, node := range nodes {
			if node.GroupID == "" && !node.BatchRoot {
				targets = append(targets, node)
			}
		}
	}
	if len(targets) == 0 {
		return nil
	}
	startX := math.Inf(1)
	startY := math.Inf(1)
	for _, node := range targets {
		startX = math.Min(startX, node.X)
		startY = math.Min(startY, node.Y)
	}
	positions := map[string]Point{}
	x, y, rowHeight := startX, startY, 0.0
	for index, node := range targets {
		if index > 0 && index%4 == 0 {
			x = startX
			y += rowHeight + layoutGapY
			rowHeight = 0
		}
		positions[node.ID] = Point{X: x, Y: y}
		x += node.Width + layoutGapX
		rowHeight = math.Max(rowHeight, node.Height)
	}
	// 组节点移动时，其未显式指定的子节点跟随平移。
	for _, group := range targets {
		if group.Type != "group" {
			continue
		}
		targetPos, ok := positions[group.ID]
		if !ok {
			continue
		}
		offsetX := targetPos.X - group.X
		offsetY := targetPos.Y - group.Y
		for _, node := range nodes {
			if node.GroupID == group.ID {
				if _, explicit := positions[node.ID]; !explicit {
					positions[node.ID] = Point{X: node.X + offsetX, Y: node.Y + offsetY}
				}
			}
		}
	}
	changes := make([]PositionChange, 0, len(positions))
	for _, node := range nodes {
		if pos, ok := positions[node.ID]; ok {
			changes = append(changes, PositionChange{NodeID: node.ID, X: pos.X, Y: pos.Y})
		}
	}
	return changes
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
