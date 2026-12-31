package canvaslayout_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	layout "mfncanvas/internal/shared/canvaslayout"
)

type goldenFixture struct {
	Version   int          `json:"version"`
	Tolerance float64      `json:"tolerance"`
	Cases     []goldenCase `json:"cases"`
}

type goldenCase struct {
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Mode        string                     `json:"mode"`
	Nodes       []layout.Node              `json:"nodes"`
	Edges       []layout.Edge              `json:"edges"`
	Expected    map[string]layout.Position `json:"expected"`
}

func TestArrangeGoldenCases(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "testdata", "canvas-layout", "golden_cases.json")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("读取共享黄金用例失败 (%s): %v", fixturePath, err)
	}
	var fixture goldenFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("解析黄金用例 JSON 失败: %v", err)
	}
	if len(fixture.Cases) < 6 {
		t.Fatalf("黄金用例数量不足，期望 >= 6，实际 %d", len(fixture.Cases))
	}
	tolerance := fixture.Tolerance
	if tolerance <= 0 {
		tolerance = 0.01
	}

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			changes := layout.Arrange(tc.Nodes, tc.Edges, nil, layout.Mode(tc.Mode))
			if len(changes) != len(tc.Expected) {
				t.Fatalf("变更节点数不匹配: got=%d want=%d, changes=%+v", len(changes), len(tc.Expected), changes)
			}
			got := make(map[string]layout.Position, len(changes))
			for _, change := range changes {
				got[change.NodeID] = layout.Position{X: change.X, Y: change.Y}
			}
			for id, wantPos := range tc.Expected {
				gotPos, ok := got[id]
				if !ok {
					t.Fatalf("缺少节点 %s 的排布结果", id)
				}
				if math.Abs(gotPos.X-wantPos.X) > tolerance || math.Abs(gotPos.Y-wantPos.Y) > tolerance {
					t.Errorf("节点 %s 坐标漂移: got=(%.4f, %.4f) want=(%.4f, %.4f) tolerance=%.4f",
						id, gotPos.X, gotPos.Y, wantPos.X, wantPos.Y, tolerance)
				}
			}
		})
	}
}

func TestArrangeByTypeIgnoresEdges(t *testing.T) {
	nodes := []layout.Node{
		{ID: "t1", Type: "text", X: 0, Y: 0, Width: 200, Height: 120},
		{ID: "v1", Type: "video", X: 300, Y: 0, Width: 260, Height: 160},
		{ID: "i1", Type: "image", X: 600, Y: 0, Width: 240, Height: 140},
	}
	edges := []layout.Edge{{From: "t1", To: "v1"}, {From: "v1", To: "i1"}}

	changes := layout.Arrange(nodes, edges, nil, layout.ModeByType)
	if len(changes) != 3 {
		t.Fatalf("期望 3 个变更，实际 %d", len(changes))
	}
	pos := make(map[string]layout.Position, len(changes))
	for _, c := range changes {
		pos[c.NodeID] = layout.Position{X: c.X, Y: c.Y}
	}
	// text(y=0) -> image(y=120+96=216) -> video(y=216+140+96=452)
	if pos["t1"].Y != 0 || pos["i1"].Y != 216 || pos["v1"].Y != 452 {
		t.Fatalf("byType 泳道纵坐标错误: %+v", pos)
	}
}

func TestArrangeGroupChildrenFollowAndLockedGroupStaysFixedObstacle(t *testing.T) {
	// 1. 不含锁定子节点的分组参与排布并带动组内子节点同步平移；含锁定子节点的分组整体固定并作为障碍避让。
	nodes := []layout.Node{
		{ID: "n1", Type: "text", X: 120, Y: 120, Width: 240, Height: 160},
		{ID: "gFree", Type: "group", X: 600, Y: 100, Width: 300, Height: 220},
		{ID: "childFree", Type: "text", X: 630, Y: 140, Width: 180, Height: 100, GroupID: "gFree"},
		{ID: "gLocked", Type: "group", X: 100, Y: 100, Width: 400, Height: 260},
		{ID: "childInLocked", Type: "text", X: 130, Y: 130, Width: 140, Height: 100, GroupID: "gLocked"},
		{ID: "childLocked", Type: "image", X: 300, Y: 130, Width: 160, Height: 100, GroupID: "gLocked", Locked: true},
		{ID: "lockedTop", Type: "text", X: 100, Y: 500, Width: 200, Height: 120, Locked: true},
	}

	changes := layout.Arrange(nodes, nil, nil, layout.ModeAuto)
	pos := make(map[string]layout.Position, len(changes))
	for _, c := range changes {
		pos[c.NodeID] = layout.Position{X: c.X, Y: c.Y}
	}
	for _, fixedID := range []string{"lockedTop", "gLocked", "childInLocked", "childLocked"} {
		if _, moved := pos[fixedID]; moved {
			t.Fatalf("固定节点或含锁定子节点的分组及其子节点不应移动: %s -> %+v", fixedID, pos[fixedID])
		}
	}
	groupPos, ok := pos["gFree"]
	if !ok {
		t.Fatal("不含锁定子节点的分组应参与排布")
	}
	childPos, ok := pos["childFree"]
	if !ok {
		t.Fatal("自由分组内的未锁定子节点应随组同步平移")
	}
	dx := groupPos.X - 600
	dy := groupPos.Y - 100
	if math.Abs((childPos.X-630)-dx) > 0.01 || math.Abs((childPos.Y-140)-dy) > 0.01 {
		t.Fatalf("组内子节点平移偏移不一致: groupDelta=(%.2f,%.2f) childDelta=(%.2f,%.2f)",
			dx, dy, childPos.X-630, childPos.Y-140)
	}
	// 校验 n1 与 gFree 均未与 gLocked (100..500, 100..360) 重叠（满足 ObstacleGap=64）。
	for _, moved := range []struct {
		id   string
		w, h float64
	}{
		{"n1", 240, 160},
		{"gFree", 300, 220},
	} {
		p := pos[moved.id]
		overlapX := p.X < 500+layout.ObstacleGap && 100 < p.X+moved.w+layout.ObstacleGap
		overlapY := p.Y < 360+layout.ObstacleGap && 100 < p.Y+moved.h+layout.ObstacleGap
		if overlapX && overlapY {
			t.Fatalf("节点 %s (%+v) 压盖或过近于含锁定子节点的固定分组 gLocked", moved.id, p)
		}
	}

	// 2. 显式请求移动含锁定子节点的分组也应被忽略，不破坏锁定子节点归属。
	explicit := layout.Arrange(nodes, nil, []string{"n1", "gLocked"}, layout.ModeAuto)
	if len(explicit) != 0 {
		t.Fatalf("仅 1 个可移动节点与 1 个含锁定子节点分组时应不移动，实际 %+v", explicit)
	}
}

func TestArrangeModeFlowAvoidsUnselectedNodes(t *testing.T) {
	nodes := []layout.Node{
		{ID: "a", Type: "text", X: 100, Y: 100, Width: 200, Height: 120},
		{ID: "b", Type: "image", X: 400, Y: 100, Width: 200, Height: 120},
		// 未选中的普通节点恰好占据原点 (100, 100) 附近，ModeFlow 必须将其纳入障碍避让。
		{ID: "unselected", Type: "video", X: 100, Y: 100, Width: 220, Height: 140},
	}
	edges := []layout.Edge{{From: "a", To: "b"}}

	changes := layout.Arrange(nodes, edges, []string{"a", "b"}, layout.ModeFlow)
	if len(changes) != 2 {
		t.Fatalf("期望 2 个选中节点变更，实际 %+v", changes)
	}
	pos := make(map[string]layout.Position, len(changes))
	for _, c := range changes {
		pos[c.NodeID] = layout.Position{X: c.X, Y: c.Y}
	}
	if _, moved := pos["unselected"]; moved {
		t.Fatal("未选中节点不应移动")
	}
	// unselected 占 [100..320, 100..240]，加 ObstacleGap=64 后，选中节点 a 与 b 必须严格避开。
	for _, id := range []string{"a", "b"} {
		p := pos[id]
		overlapX := p.X < 320+layout.ObstacleGap && 100 < p.X+200+layout.ObstacleGap
		overlapY := p.Y < 240+layout.ObstacleGap && 100 < p.Y+120+layout.ObstacleGap
		if overlapX && overlapY {
			t.Fatalf("ModeFlow 排布选中子集时节点 %s (%+v) 压盖了未选中普通节点 unselected", id, p)
		}
	}
}

func TestNormalizeModeAndMinimumCandidates(t *testing.T) {
	if got := layout.NormalizeMode(""); got != layout.ModeAuto {
		t.Fatalf("空模式应归一化为 auto，实际 %q", got)
	}
	if got := layout.NormalizeMode("unknown"); got != layout.ModeAuto {
		t.Fatalf("未知模式应归一化为 auto，实际 %q", got)
	}
	for _, mode := range []layout.Mode{layout.ModeAuto, layout.ModeFlow, layout.ModeByType, layout.ModeRow, layout.ModeColumn, layout.ModeGrid} {
		if got := layout.NormalizeMode(string(mode)); got != mode {
			t.Fatalf("合法模式 %q 归一化失败，实际 %q", mode, got)
		}
	}
	single := []layout.Node{{ID: "only", Type: "text", X: 10, Y: 20, Width: 200, Height: 120}}
	if changes := layout.Arrange(single, nil, nil, layout.ModeAuto); len(changes) != 0 {
		t.Fatalf("少于 2 个可移动节点应返回 nil，实际 %+v", changes)
	}
}

func TestArrangeSanitizesNaNInfAndExtremeCoordinates(t *testing.T) {
	nodes := []layout.Node{
		{ID: "nan-node", Type: "text", X: math.NaN(), Y: math.NaN(), Width: math.NaN(), Height: math.NaN()},
		{ID: "inf-node", Type: "image", X: math.Inf(1), Y: math.Inf(-1), Width: math.Inf(1), Height: -100},
		{ID: "huge-node", Type: "video", X: 5_000_000, Y: -9_000_000, Width: 2_000_000, Height: 2_000_000},
		{ID: "normal-node", Type: "text", X: 100, Y: 200, Width: 240, Height: 160},
		// 含 NaN/Inf/超界坐标的锁定障碍物节点也必须安全归零兜底，绝不拖垮避让循环。
		{ID: "bad-obstacle", Type: "image", X: math.NaN(), Y: math.Inf(1), Width: math.Inf(1), Height: math.NaN(), Locked: true},
	}
	edges := []layout.Edge{{From: "nan-node", To: "inf-node"}}

	for _, mode := range []layout.Mode{layout.ModeAuto, layout.ModeFlow, layout.ModeByType, layout.ModeRow, layout.ModeColumn, layout.ModeGrid} {
		t.Run(string(mode), func(t *testing.T) {
			changes := layout.Arrange(nodes, edges, nil, mode)
			if len(changes) != 4 {
				t.Fatalf("mode=%s 期望 4 个可移动节点返回变更，实际 %d: %+v", mode, len(changes), changes)
			}
			for _, c := range changes {
				if math.IsNaN(c.X) || math.IsInf(c.X, 0) || math.IsNaN(c.Y) || math.IsInf(c.Y, 0) {
					t.Fatalf("mode=%s 节点 %s 产出非法坐标: (%v, %v)", mode, c.NodeID, c.X, c.Y)
				}
			}
		})
	}
}

func TestArrangeProjectsCrossGroupSourceEdgesToParentGroup(t *testing.T) {
	// 顶层 group "grp-assets" 内含商品卡 "prod-1"，顶层新建分镜 "shot-1" 与 "shot-2" 连线自 "prod-1"，
	// 另有一个无连线的孤立节点 "loose-note"。顶层 Arrange 必须将 "prod-1 -> shot-*" 映射为 "grp-assets -> shot-*"，
	// 使分镜紧贴源商品卡所在组右侧列排布，而不是脱落为孤立节点掉到下方泳道。
	nodes := []layout.Node{
		{ID: "grp-assets", Type: "group", X: 100, Y: 100, Width: 380, Height: 460},
		{ID: "prod-1", Type: "product", X: 148, Y: 148, Width: 280, Height: 360, GroupID: "grp-assets"},
		{ID: "shot-1", Type: "image", X: 50, Y: 900, Width: 340, Height: 340},
		{ID: "shot-2", Type: "image", X: 50, Y: 1300, Width: 340, Height: 340},
		{ID: "loose-note", Type: "text", X: 900, Y: 1200, Width: 340, Height: 240},
	}
	edges := []layout.Edge{
		{From: "prod-1", To: "shot-1"},
		{From: "prod-1", To: "shot-2"},
	}

	changes := layout.Arrange(nodes, edges, nil, layout.ModeAuto)
	pos := make(map[string]layout.Position, len(changes))
	for _, c := range changes {
		pos[c.NodeID] = layout.Position{X: c.X, Y: c.Y}
	}

	grpPos, ok := pos["grp-assets"]
	if !ok {
		t.Fatalf("expected grp-assets in layout changes, got %+v", pos)
	}
	shot1Pos, ok1 := pos["shot-1"]
	shot2Pos, ok2 := pos["shot-2"]
	if !ok1 || !ok2 {
		t.Fatalf("expected shot-1 and shot-2 in layout changes, got %+v", pos)
	}

	wantShotX := grpPos.X + 380 + layout.FlowColumnGap
	if math.Abs(shot1Pos.X-wantShotX) > 0.01 || math.Abs(shot2Pos.X-wantShotX) > 0.01 {
		t.Fatalf("新建分镜未紧贴源商品卡所在组右侧排版: grpX=%.1f wantShotX=%.1f got shot1=%+v shot2=%+v",
			grpPos.X, wantShotX, shot1Pos, shot2Pos)
	}
	if math.Abs((shot2Pos.Y)-(shot1Pos.Y+340+layout.FlowRowGap)) > 0.01 {
		t.Fatalf("同列分镜纵向间距不符合 FlowRowGap: shot1=%+v shot2=%+v", shot1Pos, shot2Pos)
	}
}
