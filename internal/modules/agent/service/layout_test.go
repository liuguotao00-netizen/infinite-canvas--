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

func TestNextNodeCenterTextDefaultSizeAndIgnoresParentGroupBox(t *testing.T) {
	// 1. 普通 text 节点在 override == nil 时必须按 NodeSize("text") (340×240) 计算中心，
	//    显式传入主剧本 override (550×600) 时才按大尺寸计算。
	anchor := []LayoutNode{{ID: "src", Type: "product", X: 100, Y: 100, Width: 280, Height: 360}}
	normalTextCenter := NextNodeCenter(anchor, []string{"src"}, "text", nil, Point{})
	// startX = 100 + 280 + 96 + 340/2 = 646; startY = 100 + 240/2 = 220
	if math.Abs(normalTextCenter.X-646) > 0.01 || math.Abs(normalTextCenter.Y-220) > 0.01 {
		t.Fatalf("普通 text 节点未采用 340×240 默认尺寸: got=%+v want=(646, 220)", normalTextCenter)
	}
	scriptOverride := &Size{Width: 550, Height: 600}
	scriptCenter := NextNodeCenter(anchor, []string{"src"}, "text", scriptOverride, Point{})
	// startX = 100 + 280 + 96 + 550/2 = 751; startY = 100 + 600/2 = 400
	if math.Abs(scriptCenter.X-751) > 0.01 || math.Abs(scriptCenter.Y-400) > 0.01 {
		t.Fatalf("主剧本 override 尺寸未生效: got=%+v want=(751, 400)", scriptCenter)
	}

	// 2. 源商品卡位于大型父 group 内部：
	//    (a) 碰撞检测必须跳过 group 容器虚框，不能把新建分镜踢飞到 group 底部 (y > 1500)；
	//    (b) 未传 sourceIDs 回退选锚点时也允许选中 group 内部的普通内容节点。
	groupedNodes := []LayoutNode{
		{ID: "grp-1", Type: "group", X: 52, Y: 52, Width: 1400, Height: 1400},
		{ID: "prod-in-group", Type: "product", X: 100, Y: 100, Width: 280, Height: 360, GroupID: "grp-1"},
	}
	shotFromSource := NextNodeCenter(groupedNodes, []string{"prod-in-group"}, "text", nil, Point{X: 0, Y: 0})
	if math.Abs(shotFromSource.X-646) > 0.01 || math.Abs(shotFromSource.Y-220) > 0.01 {
		t.Fatalf("组内商品卡右侧新建分镜被父 group 外框错误推飞: got=%+v want=(646, 220)", shotFromSource)
	}
	shotFallbackAnchor := NextNodeCenter(groupedNodes, nil, "text", nil, Point{X: 0, Y: 0})
	if math.Abs(shotFallbackAnchor.X-646) > 0.01 || math.Abs(shotFallbackAnchor.Y-220) > 0.01 {
		t.Fatalf("无显式 sourceIDs 时未能回退锚定组内内容节点: got=%+v want=(646, 220)", shotFallbackAnchor)
	}
}
