package canvaslayout

import (
	"math"
	"sort"
)

// layoutGraphBlock 实现单个连通分量的分层流式排版：
// DFS 断环 → 最长路径从左到右分层 → 4 轮重心法降交叉 → 子节点纵向居中对齐父节点。
// 同列节点按顺序向下推开，列宽取本列最宽节点，确保块内无重叠。
func layoutGraphBlock(nodes []Node, edges []Edge) layoutBlock {
	byID := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}

	ordered := append([]Node(nil), nodes...)
	sort.Slice(ordered, func(i, j int) bool {
		return compareByOriginalPosition(ordered[i], ordered[j])
	})

	outbound := make(map[string][]string, len(nodes))
	hasInbound := make(map[string]bool, len(nodes))
	for _, edge := range edges {
		outbound[edge.From] = append(outbound[edge.From], edge.To)
		hasInbound[edge.To] = true
	}

	dagOut := make(map[string][]string, len(nodes))
	dagIn := make(map[string][]string, len(nodes))
	state := make(map[string]uint8, len(nodes)) // 0: unvisited, 1: visiting, 2: visited

	var visit func(id string)
	visit = func(id string) {
		state[id] = 1
		for _, target := range outbound[id] {
			if state[target] == 1 {
				continue // 回边：只断开这一条，环上其余依赖方向保留
			}
			dagOut[id] = append(dagOut[id], target)
			dagIn[target] = append(dagIn[target], id)
			if state[target] == 0 {
				visit(target)
			}
		}
		state[id] = 2
	}

	for _, node := range ordered {
		if !hasInbound[node.ID] && state[node.ID] == 0 {
			visit(node.ID)
		}
	}
	for _, node := range ordered {
		if state[node.ID] == 0 {
			visit(node.ID)
		}
	}

	// Kahn 最长路径分层
	layerByID := make(map[string]int, len(nodes))
	pending := make(map[string]int, len(nodes))
	queue := make([]string, 0, len(nodes))
	for _, node := range ordered {
		deg := len(dagIn[node.ID])
		pending[node.ID] = deg
		if deg == 0 {
			queue = append(queue, node.ID)
			layerByID[node.ID] = 0
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		nextLayer := layerByID[id] + 1
		for _, target := range dagOut[id] {
			if nextLayer > layerByID[target] {
				layerByID[target] = nextLayer
			}
			pending[target]--
			if pending[target] == 0 {
				queue = append(queue, target)
			}
		}
	}

	maxLayer := 0
	for _, layer := range layerByID {
		if layer > maxLayer {
			maxLayer = layer
		}
	}
	layerCount := maxLayer + 1
	layers := make([][]string, layerCount)
	for _, node := range ordered {
		layer := layerByID[node.ID]
		layers[layer] = append(layers[layer], node.ID)
	}

	// 4 轮重心法降交叉（前向 + 反向）
	indexInLayer := make(map[string]int, len(nodes))
	reindex := func(layer []string) {
		for idx, id := range layer {
			indexInLayer[id] = idx
		}
	}
	for _, layer := range layers {
		reindex(layer)
	}
	sortByBarycenter := func(layer []string, neighbors map[string][]string) {
		score := make(map[string]float64, len(layer))
		for _, id := range layer {
			linked := neighbors[id]
			if len(linked) == 0 {
				score[id] = float64(indexInLayer[id])
				continue
			}
			sum := 0.0
			for _, other := range linked {
				sum += float64(indexInLayer[other])
			}
			score[id] = sum / float64(len(linked))
		}
		sort.SliceStable(layer, func(i, j int) bool {
			si, sj := score[layer[i]], score[layer[j]]
			if si != sj {
				return si < sj
			}
			return indexInLayer[layer[i]] < indexInLayer[layer[j]]
		})
		reindex(layer)
	}

	for sweep := 0; sweep < 4; sweep++ {
		for l := 1; l < layerCount; l++ {
			sortByBarycenter(layers[l], dagIn)
		}
		for l := layerCount - 2; l >= 0; l-- {
			sortByBarycenter(layers[l], dagOut)
		}
	}

	// 按层从左到右计算坐标，子节点纵向居中对齐父节点
	positions := make(map[string]Position, len(nodes))
	columnX := 0.0
	for _, layer := range layers {
		previousBottom := math.Inf(-1)
		maxColWidth := 0.0
		for _, id := range layer {
			node := byID[id]
			if node.Width > maxColWidth {
				maxColWidth = node.Width
			}
			parentCenterSum := 0.0
			parentCount := 0
			for _, parentID := range dagIn[id] {
				if parentPos, ok := positions[parentID]; ok {
					parentCenterSum += parentPos.Y + byID[parentID].Height/2
					parentCount++
				}
			}
			var desiredTop float64
			if parentCount > 0 {
				desiredTop = parentCenterSum/float64(parentCount) - node.Height/2
			} else if !math.IsInf(previousBottom, 0) {
				desiredTop = previousBottom + FlowRowGap
			} else {
				desiredTop = 0
			}
			y := math.Max(desiredTop, previousBottom+FlowRowGap)
			positions[id] = Position{X: columnX, Y: y}
			previousBottom = y + node.Height
		}
		columnX += maxColWidth + FlowColumnGap
	}

	minY := math.Inf(1)
	for _, pos := range positions {
		if pos.Y < minY {
			minY = pos.Y
		}
	}
	height := 0.0
	for id, pos := range positions {
		pos.Y -= minY
		positions[id] = pos
		if bottom := pos.Y + byID[id].Height; bottom > height {
			height = bottom
		}
	}
	return layoutBlock{
		positions: positions,
		width:     columnX - FlowColumnGap,
		height:    height,
		anchor:    layoutOrigin(nodes),
	}
}

// projectCrossGroupEdges 在顶层或选区流式排版前保留跨组依赖拓扑：
// 当候选节点的连线端点指向某个 group 内部的子节点（其父组在当前候选集中）时，
// 将该端点提升映射为对应父 group ID，使派生分镜/套图紧贴源商品卡/角色卡所在组右侧排版，避免被剥离为孤立节点。
func projectCrossGroupEdges(byID map[string]Node, candidateSet map[string]bool, connections []Edge) []Edge {
	if len(connections) == 0 {
		return nil
	}
	resolveEndpoint := func(id string) string {
		if candidateSet[id] {
			return id
		}
		if node, ok := byID[id]; ok && node.GroupID != "" && candidateSet[node.GroupID] {
			return node.GroupID
		}
		return id
	}
	projected := make([]Edge, 0, len(connections))
	for _, conn := range connections {
		from := resolveEndpoint(conn.From)
		to := resolveEndpoint(conn.To)
		if from == to || !candidateSet[from] || !candidateSet[to] {
			continue
		}
		projected = append(projected, Edge{From: from, To: to})
	}
	return projected
}

// layoutCanvasGraph 拆分连通分量：节点数 >= 2 的分量走流式分层，孤立节点合并走媒体泳道，最后统一装箱避让障碍物。
func layoutCanvasGraph(nodes []Node, connections []Edge, obstacles []layoutRect) map[string]Position {
	if len(nodes) == 0 {
		return make(map[string]Position)
	}
	ids := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		ids[node.ID] = true
	}

	edgeKeys := make(map[string]bool, len(connections))
	edges := make([]Edge, 0, len(connections))
	for _, conn := range connections {
		if conn.From == conn.To || !ids[conn.From] || !ids[conn.To] {
			continue
		}
		key := conn.From + "\x00" + conn.To
		if edgeKeys[key] {
			continue
		}
		edgeKeys[key] = true
		edges = append(edges, conn)
	}

	parent := make(map[string]string, len(nodes))
	for _, node := range nodes {
		parent[node.ID] = node.ID
	}
	find := func(id string) string {
		root := id
		for parent[root] != root {
			root = parent[root]
		}
		parent[id] = root
		return root
	}
	for _, edge := range edges {
		parent[find(edge.From)] = find(edge.To)
	}

	componentOrder := make([]string, 0, len(nodes))
	components := make(map[string][]Node, len(nodes))
	for _, node := range nodes {
		root := find(node.ID)
		if _, exists := components[root]; !exists {
			componentOrder = append(componentOrder, root)
		}
		components[root] = append(components[root], node)
	}

	graphBlocks := make([]layoutBlock, 0)
	looseNodes := make([]Node, 0)
	for _, root := range componentOrder {
		members := components[root]
		if len(members) == 1 {
			looseNodes = append(looseNodes, members[0])
			continue
		}
		memberIDs := make(map[string]bool, len(members))
		for _, m := range members {
			memberIDs[m.ID] = true
		}
		memberEdges := make([]Edge, 0)
		for _, edge := range edges {
			if memberIDs[edge.From] {
				memberEdges = append(memberEdges, edge)
			}
		}
		graphBlocks = append(graphBlocks, layoutGraphBlock(members, memberEdges))
	}

	sort.SliceStable(graphBlocks, func(i, j int) bool {
		if graphBlocks[i].anchor.Y != graphBlocks[j].anchor.Y {
			return graphBlocks[i].anchor.Y < graphBlocks[j].anchor.Y
		}
		return graphBlocks[i].anchor.X < graphBlocks[j].anchor.X
	})

	blocks := graphBlocks
	if len(looseNodes) > 0 {
		blocks = append(blocks, layoutMediaLaneBlock(looseNodes))
	}
	return packLayoutBlocks(blocks, layoutOrigin(nodes), obstacles)
}
