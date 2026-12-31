package tools

import (
	"context"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

type arrangeStubCanvas struct {
	project agentdto.CanvasProjectSnapshot
	applied [][]map[string]any
}

func (c *arrangeStubCanvas) GetProject(_ context.Context, _, _ string) (agentdto.CanvasProjectSnapshot, error) {
	return c.project, nil
}

func (c *arrangeStubCanvas) ApplyOperations(_ context.Context, _, _, mutationID string, baseRevision int64, ops []map[string]any) (agentdto.CanvasApplyResult, error) {
	c.applied = append(c.applied, ops)
	c.project.Revision = baseRevision + 1
	return agentdto.CanvasApplyResult{Revision: c.project.Revision, MutationID: mutationID}, nil
}

func (c *arrangeStubCanvas) ApplyOperationsWithSnapshot(ctx context.Context, userID, projectID, mutationID string, baseRevision int64, ops []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	res, err := c.ApplyOperations(ctx, userID, projectID, mutationID, baseRevision, ops)
	return agentdto.CanvasSemanticSnapshotResult{Revision: res.Revision, MutationID: res.MutationID}, err
}

func (c *arrangeStubCanvas) UndoSemanticSnapshot(_ context.Context, _, _, _, _, _ string, _ func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}

func (c *arrangeStubCanvas) RenameProject(_ context.Context, _, _, _ string) error { return nil }

func TestArrangeNodesFiltersStackAndCollapsedGroupChildren(t *testing.T) {
	canvas := &arrangeStubCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID:       "p1",
			Revision: 1,
			Nodes: []map[string]any{
				// 顶层可见节点与容器
				{"id": "top-a", "type": "text", "title": "A", "position": map[string]any{"x": 0.0, "y": 0.0}, "width": 300.0, "height": 200.0, "metadata": map[string]any{}},
				{"id": "top-b", "type": "text", "title": "B", "position": map[string]any{"x": 50.0, "y": 50.0}, "width": 300.0, "height": 200.0, "metadata": map[string]any{}},
				// Stack 容器及其隐藏成员
				{"id": "stack-1", "type": "group", "title": "堆叠", "position": map[string]any{"x": 100.0, "y": 100.0}, "width": 320.0, "height": 240.0, "metadata": map[string]any{"groupKind": "stack", "collapsed": true}},
				{"id": "stack-child-1", "type": "image", "title": "S1", "position": map[string]any{"x": 110.0, "y": 110.0}, "width": 200.0, "height": 200.0, "metadata": map[string]any{"groupId": "stack-1"}},
				{"id": "stack-child-2", "type": "image", "title": "S2", "position": map[string]any{"x": 120.0, "y": 120.0}, "width": 200.0, "height": 200.0, "metadata": map[string]any{"groupId": "stack-1"}},
				// 折叠普通分组及其隐藏成员
				{"id": "grp-collapsed", "type": "group", "title": "折叠组", "position": map[string]any{"x": 200.0, "y": 200.0}, "width": 300.0, "height": 56.0, "metadata": map[string]any{"collapsed": true}},
				{"id": "grp-collapsed-child", "type": "text", "title": "GC", "position": map[string]any{"x": 210.0, "y": 210.0}, "width": 240.0, "height": 120.0, "metadata": map[string]any{"groupId": "grp-collapsed"}},
				// 展开普通分组及其可见成员（随组平移应保留）
				{"id": "grp-open", "type": "group", "title": "展开组", "position": map[string]any{"x": 400.0, "y": 400.0}, "width": 400.0, "height": 300.0, "metadata": map[string]any{"collapsed": false}},
				{"id": "grp-open-child", "type": "text", "title": "GO", "position": map[string]any{"x": 420.0, "y": 420.0}, "width": 240.0, "height": 120.0, "metadata": map[string]any{"groupId": "grp-open"}},
			},
		},
	}
	reg := NewRegistry(canvas, nil, nil, nil, nil, nil, nil)

	// 1. 全画布整理：不得对 stack-child-1 / stack-child-2 / grp-collapsed-child 生成坐标修改。
	res, _, err := reg.Execute(&ExecContext{
		Ctx: context.Background(), UserID: "u1", ProjectID: "p1", RunID: "r1", CallID: "c1",
	}, "arrange_nodes", map[string]any{"mode": "row"})
	if err != nil {
		t.Fatalf("arrange_nodes failed: %v", err)
	}
	arranged, _ := res["arrangedNodeIds"].([]string)
	arrangedSet := map[string]bool{}
	for _, id := range arranged {
		arrangedSet[id] = true
	}
	for _, hiddenID := range []string{"stack-child-1", "stack-child-2", "grp-collapsed-child"} {
		if arrangedSet[hiddenID] {
			t.Fatalf("hidden child %s must NOT be arranged, got arranged=%v", hiddenID, arranged)
		}
	}
	for _, visibleID := range []string{"top-a", "top-b", "stack-1", "grp-collapsed", "grp-open", "grp-open-child"} {
		if !arrangedSet[visibleID] {
			t.Fatalf("expected visible node %s to be arranged, got arranged=%v", visibleID, arranged)
		}
	}

	// 2. 显式传入仅含隐藏子节点的 nodeIds：过滤后不足 2 个可见节点，返回空 arrangedNodeIds 且不误触发全画布整理。
	canvas.applied = nil
	resHiddenOnly, _, err := reg.Execute(&ExecContext{
		Ctx: context.Background(), UserID: "u1", ProjectID: "p1", RunID: "r1", CallID: "c2",
	}, "arrange_nodes", map[string]any{
		"mode":    "row",
		"nodeIds": []any{"stack-child-1", "stack-child-2", "grp-collapsed-child"},
	})
	if err != nil {
		t.Fatalf("arrange_nodes hidden-only failed: %v", err)
	}
	if ids, _ := resHiddenOnly["arrangedNodeIds"].([]string); len(ids) != 0 {
		t.Fatalf("hidden-only request must arrange 0 nodes, got %v", ids)
	}
	if len(canvas.applied) != 0 {
		t.Fatalf("hidden-only request must not apply canvas ops, got %d", len(canvas.applied))
	}
}
