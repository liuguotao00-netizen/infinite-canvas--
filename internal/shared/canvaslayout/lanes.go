package canvaslayout

import (
	"math"
	"sort"
)

// laneOf 将画布节点类型映射到媒体泳道（与前端 canvasLayoutLane 严格一致）。
func laneOf(nodeType string) string {
	switch nodeType {
	case "video":
		return "video"
	case "audio":
		return "audio"
	case "image", "panorama":
		return "image"
	default:
		return "text"
	}
}

// layoutMediaLaneBlock 将无连线节点按 text / image / video / audio 泳道逐行排布，
// 每行按节点实际宽高排列，避免统一大网格带来的大片留白。
func layoutMediaLaneBlock(nodes []Node) layoutBlock {
	positions := make(map[string]Position, len(nodes))
	top := 0.0
	width := 0.0

	for _, lane := range LaneOrder() {
		laneNodes := make([]Node, 0)
		for _, node := range nodes {
			if laneOf(node.Type) == lane {
				laneNodes = append(laneNodes, node)
			}
		}
		if len(laneNodes) == 0 {
			continue
		}
		sort.Slice(laneNodes, func(i, j int) bool {
			return compareByOriginalPosition(laneNodes[i], laneNodes[j])
		})
		columns := int(math.Ceil(math.Sqrt(float64(len(laneNodes)))))
		if columns < 1 {
			columns = 1
		}
		if columns > LaneMaxColumns {
			columns = LaneMaxColumns
		}
		for start := 0; start < len(laneNodes); start += columns {
			end := start + columns
			if end > len(laneNodes) {
				end = len(laneNodes)
			}
			row := laneNodes[start:end]
			x := 0.0
			rowHeight := 0.0
			for _, node := range row {
				positions[node.ID] = Position{X: x, Y: top}
				x += node.Width + GridNodeGap
				if node.Height > rowHeight {
					rowHeight = node.Height
				}
			}
			if rowWidth := x - GridNodeGap; rowWidth > width {
				width = rowWidth
			}
			top += rowHeight + GridNodeGap
		}
		top += LaneGap - GridNodeGap
	}

	height := top - LaneGap
	if height < 0 {
		height = 0
	}
	return layoutBlock{
		positions: positions,
		width:     width,
		height:    height,
		anchor:    layoutOrigin(nodes),
	}
}
