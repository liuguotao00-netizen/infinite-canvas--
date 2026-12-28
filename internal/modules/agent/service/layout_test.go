package service

import (
	"math"
	"testing"

	"mfncanvas/internal/shared/canvascap"
)

func TestNodeSizeMatchesCanvasCap(t *testing.T) {
	reg := canvascap.BuiltinRegistry()
	for _, nodeType := range reg.Types() {
		wantW, wantH, ok := reg.DefaultSize(nodeType)
		if !ok {
			t.Fatalf("missing default size for %s", nodeType)
		}
		got := NodeSize(nodeType)
		if got.Width != wantW || got.Height != wantH {
			t.Fatalf("NodeSize(%q) = %+v, want %.0f×%.0f", nodeType, got, wantW, wantH)
		}
	}
	// 重点回归：panorama 默认尺寸已由 420×236 修复为权威 340×170。
	if pano := NodeSize("panorama"); pano.Width != 340 || pano.Height != 170 {
		t.Fatalf("panorama NodeSize = %+v, want 340×170", pano)
	}
}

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

func TestGroupBounds(t *testing.T) {
	nodes := []LayoutNode{
		{ID: "n1", Type: "text", X: 100, Y: 50, Width: 340, Height: 240},
		{ID: "n2", Type: "image", X: 500, Y: 50, Width: 420, Height: 236},
	}
	x, y, w, h, ok := GroupBounds([]LayoutNode{nodes[0], nodes[1]})
	if !ok || math.Abs(w-916) > 0.01 || math.Abs(h-336) > 0.01 || math.Abs(x-52) > 0.01 || math.Abs(y-2) > 0.01 {
		t.Fatalf("分组范围错误: x=%v y=%v w=%v h=%v", x, y, w, h)
	}
}
