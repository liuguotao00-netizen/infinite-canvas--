// Package layout 是画布节点排布的纯几何确定性布局引擎，零数据库、零外部依赖。
//
// 本包常量与算法 1:1 对齐前端 web/src/features/canvas/lib/canvas-layout.ts，
// 作为后端 Agent（arrange_nodes）与前端自动整理的统一权威实现，
// 并通过共享黄金用例 testdata/canvas-layout/golden_cases.json 做双端防漂移对账。
package canvaslayout

import (
	"math"
	"sort"
	"strings"
)

const (
	// 与前端 web/src/features/canvas/lib/canvas-layout.ts 严格一一对应。
	FlowColumnGap  = 120.0
	FlowRowGap     = 48.0
	LaneGap        = 96.0
	GridNodeGap    = 48.0
	LaneMaxColumns = 6
	BlockGap       = 160.0
	ObstacleGap    = 64.0
	RowColGridGap  = 32.0

	defaultNodeWidth  = 340.0
	defaultNodeHeight = 240.0

	// maxValidCoordAbs 限制画布节点世界坐标与尺寸的安全绝对值上限（±1e6），
	// 防止 NaN/Inf 或异常极大坐标破坏排序弱序或导致碰撞避让循环退化。
	maxValidCoordAbs = 1_000_000.0
)

// LaneOrder 返回无连线节点的媒体泳道从上到下的稳定顺序。
func LaneOrder() []string { return []string{"text", "image", "video", "audio"} }

// Mode 表示画布整理排版模式。
type Mode string

const (
	ModeAuto   Mode = "auto"
	ModeFlow   Mode = "flow"
	ModeByType Mode = "byType"
	ModeRow    Mode = "row"
	ModeColumn Mode = "column"
	ModeGrid   Mode = "grid"
)

// NormalizeMode 将外部传入的模式字符串归一化为受支持的 Mode，空值或未知值回退为 ModeAuto。
func NormalizeMode(raw string) Mode {
	switch Mode(strings.TrimSpace(raw)) {
	case ModeFlow:
		return ModeFlow
	case ModeByType:
		return ModeByType
	case ModeRow:
		return ModeRow
	case ModeColumn:
		return ModeColumn
	case ModeGrid:
		return ModeGrid
	default:
		return ModeAuto
	}
}

// Node 是布局引擎所需的最小节点几何快照。
type Node struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Locked    bool    `json:"locked,omitempty"`
	GroupID   string  `json:"groupId,omitempty"`
	BatchRoot bool    `json:"batchRoot,omitempty"`
}

func sanitizeLayoutCoord(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > maxValidCoordAbs {
		return 0
	}
	return v
}

func sanitizeLayoutDimension(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > maxValidCoordAbs {
		return fallback
	}
	return v
}

func (n Node) normalized() Node {
	n.X = sanitizeLayoutCoord(n.X)
	n.Y = sanitizeLayoutCoord(n.Y)
	n.Width = sanitizeLayoutDimension(n.Width, defaultNodeWidth)
	n.Height = sanitizeLayoutDimension(n.Height, defaultNodeHeight)
	return n
}

// Edge 是一条有向依赖连线（From -> To）。
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Position 表示节点左上角世界坐标。
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Change 表示单个节点的排布目标坐标。
type Change struct {
	NodeID string
	X      float64
	Y      float64
}

type layoutRect struct {
	left   float64
	top    float64
	right  float64
	bottom float64
}

type layoutBlock struct {
	positions map[string]Position
	width     float64
	height    float64
	anchor    Position
}

func nodeBounds(n Node) layoutRect {
	return layoutRect{
		left:   n.X,
		top:    n.Y,
		right:  n.X + n.Width,
		bottom: n.Y + n.Height,
	}
}

func compareByOriginalPosition(a, b Node) bool {
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	if a.X != b.X {
		return a.X < b.X
	}
	return a.ID < b.ID
}

func layoutOrigin(nodes []Node) Position {
	minX := nodes[0].X
	minY := nodes[0].Y
	for _, n := range nodes[1:] {
		if n.X < minX {
			minX = n.X
		}
		if n.Y < minY {
			minY = n.Y
		}
	}
	return Position{X: minX, Y: minY}
}

func rectsOverlap(a, b layoutRect, gap float64) bool {
	return a.left < b.right+gap &&
		b.left < a.right+gap &&
		a.top < b.bottom+gap &&
		b.top < a.bottom+gap
}

// packLayoutBlocks 把各布局块按行装箱到原选区左上角；与固定障碍物（锁定节点、选区外节点）冲突时向右或向下避让。
func packLayoutBlocks(blocks []layoutBlock, origin Position, obstacles []layoutRect) map[string]Position {
	result := make(map[string]Position)
	if len(blocks) == 0 {
		return result
	}
	totalArea := 0.0
	maxBlockWidth := 0.0
	for _, block := range blocks {
		totalArea += (block.width + BlockGap) * (block.height + BlockGap)
		if block.width > maxBlockWidth {
			maxBlockWidth = block.width
		}
	}
	rowWidth := math.Max(maxBlockWidth, math.Sqrt(totalArea)*1.6)
	rowRight := origin.X + rowWidth

	type placedRect struct {
		rect layoutRect
		gap  float64
	}
	placed := make([]placedRect, 0, len(obstacles)+len(blocks))
	for _, rect := range obstacles {
		placed = append(placed, placedRect{rect: rect, gap: ObstacleGap})
	}

	x := origin.X
	y := origin.Y
	rowBottom := origin.Y

	for _, block := range blocks {
		if x > origin.X && x+block.width > rowRight {
			x = origin.X
			y = rowBottom + BlockGap
		}
		for guard := 0; guard < 10_000; guard++ {
			rect := layoutRect{left: x, top: y, right: x + block.width, bottom: y + block.height}
			hitIndex := -1
			for idx, item := range placed {
				if rectsOverlap(rect, item.rect, item.gap) {
					hitIndex = idx
					break
				}
			}
			if hitIndex < 0 {
				break
			}
			hit := placed[hitIndex]
			nextX := hit.rect.right + hit.gap
			if nextX+block.width <= rowRight {
				x = nextX
			} else {
				x = origin.X
				y = hit.rect.bottom + hit.gap
			}
		}
		for id, pos := range block.positions {
			result[id] = Position{X: x + pos.X, Y: y + pos.Y}
		}
		placed = append(placed, placedRect{
			rect: layoutRect{left: x, top: y, right: x + block.width, bottom: y + block.height},
			gap:  BlockGap,
		})
		if y+block.height > rowBottom {
			rowBottom = y + block.height
		}
		x += block.width + BlockGap
	}
	return result
}

// layoutLinear 实现 row / column / grid 三种线性与方阵排布，间距固定为 RowColGridGap (32)。
func layoutLinear(nodes []Node, mode Mode) map[string]Position {
	result := make(map[string]Position, len(nodes))
	if len(nodes) == 0 {
		return result
	}
	sorted := append([]Node(nil), nodes...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Y != sorted[j].Y {
			return sorted[i].Y < sorted[j].Y
		}
		return sorted[i].X < sorted[j].X
	})
	origin := layoutOrigin(sorted)

	switch mode {
	case ModeRow:
		x := origin.X
		for _, node := range sorted {
			result[node.ID] = Position{X: x, Y: origin.Y}
			x += node.Width + RowColGridGap
		}
	case ModeColumn:
		y := origin.Y
		for _, node := range sorted {
			result[node.ID] = Position{X: origin.X, Y: y}
			y += node.Height + RowColGridGap
		}
	default: // ModeGrid
		columns := int(math.Ceil(math.Sqrt(float64(len(sorted)))))
		if columns < 1 {
			columns = 1
		}
		maxW, maxH := 0.0, 0.0
		for _, node := range sorted {
			if node.Width > maxW {
				maxW = node.Width
			}
			if node.Height > maxH {
				maxH = node.Height
			}
		}
		cellWidth := maxW + RowColGridGap
		cellHeight := maxH + RowColGridGap
		for index, node := range sorted {
			result[node.ID] = Position{
				X: origin.X + float64(index%columns)*cellWidth,
				Y: origin.Y + float64(index/columns)*cellHeight,
			}
		}
	}
	return result
}

// Arrange 按指定模式确定性排布画布节点。
//
// 行为约束：
//   - requestedIDs 为空时自动选取画布顶层未锁定节点（GroupID == "" && !BatchRoot && !Locked）；
//   - 锁定节点（Locked == true）以及包含锁定子节点的分组（Group）原地不动，且在 auto / flow / byType 模式下整体作为避让障碍物；
//   - 当不含锁定子节点的 group 节点参与排布并发生位移时，其未锁定且未显式指定的子节点同步平移；
//   - ModeFlow 排布选中子集时同样将未选中的普通节点与固定分组纳入障碍避让；
//   - 可移动候选节点少于 2 个时返回 nil，不做无意义位移。
func Arrange(nodes []Node, edges []Edge, requestedIDs []string, mode Mode) []Change {
	if len(nodes) == 0 {
		return nil
	}
	normalizedMode := NormalizeMode(string(mode))

	normNodes := make([]Node, len(nodes))
	byID := make(map[string]Node, len(nodes))
	for i, n := range nodes {
		norm := n.normalized()
		normNodes[i] = norm
		byID[norm.ID] = norm
	}

	// 若某分组内部包含任意锁定子节点，该分组整体必须固定为不可移动障碍物，
	// 防止分组平移造成锁定子节点脱组或被其他排布后的节点压盖。
	groupsWithLockedChild := make(map[string]bool)
	for _, node := range normNodes {
		if node.GroupID != "" && node.Locked {
			groupsWithLockedChild[node.GroupID] = true
		}
	}

	candidates := make([]Node, 0, len(normNodes))
	candidateSet := make(map[string]bool, len(normNodes))
	if len(requestedIDs) > 0 {
		seenReq := make(map[string]bool, len(requestedIDs))
		for _, id := range requestedIDs {
			if seenReq[id] {
				continue
			}
			seenReq[id] = true
			node, ok := byID[id]
			if !ok || node.Locked || (node.Type == "group" && groupsWithLockedChild[node.ID]) {
				continue
			}
			candidates = append(candidates, node)
			candidateSet[node.ID] = true
		}
	} else {
		for _, node := range normNodes {
			if node.GroupID == "" && !node.BatchRoot && !node.Locked && !(node.Type == "group" && groupsWithLockedChild[node.ID]) {
				candidates = append(candidates, node)
				candidateSet[node.ID] = true
			}
		}
	}

	if len(candidates) < 2 {
		return nil
	}

	// 收集候选节点所在的父组，避免把父组误判为障碍物挡住自身子节点。
	candidateParentGroups := make(map[string]bool)
	for _, node := range candidates {
		if node.GroupID != "" {
			candidateParentGroups[node.GroupID] = true
		}
	}

	obstacles := make([]layoutRect, 0)
	for _, node := range normNodes {
		if candidateSet[node.ID] || node.BatchRoot {
			continue
		}
		// 随组同步平移的子节点不作为障碍物。
		if node.GroupID != "" && candidateSet[node.GroupID] {
			continue
		}
		// 若仅整理某组内部子节点，父组外框不作为障碍物。
		if node.Type == "group" && candidateParentGroups[node.ID] {
			continue
		}
		// 非目标顶层节点的普通组内子节点不重复计入障碍物（已由父组外框覆盖，或在无组时为顶层节点）。
		if node.GroupID != "" && !node.Locked {
			if _, hasGroup := byID[node.GroupID]; hasGroup {
				continue
			}
		}
		obstacles = append(obstacles, nodeBounds(node))
	}

	var positions map[string]Position
	switch normalizedMode {
	case ModeRow, ModeColumn, ModeGrid:
		positions = layoutLinear(candidates, normalizedMode)
	case ModeByType:
		block := layoutMediaLaneBlock(candidates)
		positions = packLayoutBlocks([]layoutBlock{block}, layoutOrigin(candidates), obstacles)
	case ModeFlow:
		positions = layoutCanvasGraph(candidates, projectCrossGroupEdges(byID, candidateSet, edges), obstacles)
	default: // ModeAuto
		positions = layoutCanvasGraph(candidates, projectCrossGroupEdges(byID, candidateSet, edges), obstacles)
	}

	// 组节点发生位移时，其未锁定且未显式参与排布的子节点同步跟随平移。
	for _, group := range candidates {
		if group.Type != "group" {
			continue
		}
		targetPos, ok := positions[group.ID]
		if !ok {
			continue
		}
		offsetX := targetPos.X - group.X
		offsetY := targetPos.Y - group.Y
		for _, node := range normNodes {
			if node.GroupID != group.ID || node.Locked {
				continue
			}
			if _, explicit := positions[node.ID]; explicit {
				continue
			}
			positions[node.ID] = Position{X: node.X + offsetX, Y: node.Y + offsetY}
		}
	}

	changes := make([]Change, 0, len(positions))
	for _, node := range normNodes {
		if pos, ok := positions[node.ID]; ok {
			changes = append(changes, Change{NodeID: node.ID, X: pos.X, Y: pos.Y})
		}
	}
	return changes
}
