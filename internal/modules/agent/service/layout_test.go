package service

import (
	"math"
	"testing"
)

func TestNextNodeCenterAvoidsCollisions(t *testing.T) {
	nodes := []LayoutNode{{ID: "a", Type: "text", X: 0, Y: 0, Width: 340, Height: 240}}
	point := NextNodeCenter(nodes, []string{"a"}, "text", nil, Point{})
	if point.X <= 340 || point.Y < 0 {
		t.Fatalf("新节点应位于来源右侧，实际 %+v", point)
	}
	second := NextNodeCenter(append(nodes, LayoutNode{ID: "b", Type: "text", X: point.X - 170, Y: point.Y - 120, Width: 340, Height: 240}), []string{"b"}, "text", nil, Point{})
	if second.X == point.X-170 && second.Y == point.Y-120 {
		t.Fatal("布局必须避开已有节点")
	}
}

func TestArrangeNodesAndGroupFollow(t *testing.T) {
	nodes := []LayoutNode{
		{ID: "n1", Type: "text", X: 100, Y: 50, Width: 340, Height: 240},
		{ID: "n2", Type: "image", X: 500, Y: 50, Width: 420, Height: 236},
		{ID: "g1", Type: "group", X: 100, Y: 50, Width: 760, Height: 480},
		{ID: "child", Type: "text", X: 150, Y: 100, Width: 340, Height: 240, GroupID: "g1"},
	}
	changes := ArrangeNodes(nodes, nil)
	if len(changes) != 4 { // 顶层 n1/n2/g1 + g1 子节点跟随平移
		t.Fatalf("期望 4 个位置变更（含跟随子节点），实际 %d", len(changes))
	}
	x, y, w, h, ok := GroupBounds([]LayoutNode{nodes[0], nodes[1]})
	if !ok || math.Abs(w-916) > 0.01 || math.Abs(h-336) > 0.01 || math.Abs(x-52) > 0.01 || math.Abs(y-2) > 0.01 {
		t.Fatalf("分组范围错误: x=%v y=%v w=%v h=%v", x, y, w, h)
	}
}
