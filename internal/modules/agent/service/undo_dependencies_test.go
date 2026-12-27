package service

import "testing"

func TestReverseConnectedNodeAndDependencies(t *testing.T) {
	type m = map[string]any
	n := m{"id": "n", "type": "text", "title": "a"}
	src := m{"id": "src"}
	edge := m{"id": "e", "fromNodeId": "src", "toNodeId": "n"}
	create := []m{{"type": "create_node", "node": n}, {"type": "create_connection", "connection": edge}}
	nodes := []m{src, n}
	undo, e := ReverseCanvas(create, nodes, []m{edge})
	if e != nil || undo[0]["type"] != "remove_connection" || undo[1]["type"] != "remove_node" {
		t.Fatal(undo, e)
	}
	restored, e := ReverseCanvas(undo, []m{src}, nil)
	if e != nil || restored[0]["type"] != "create_node" || restored[1]["type"] != "create_connection" {
		t.Fatal(restored, e)
	}
	if _, e = ReverseCanvas(create, nodes, []m{edge, {"id": "new", "fromNodeId": "n", "toNodeId": "src"}}); e == nil {
		t.Fatal("新增依赖被删除")
	}
	patch := []m{{"type": "patch_node", "id": "n", "before": m{"title": "old"}, "patch": m{"title": "a"}}}
	n["width"] = 80
	if _, e = ReverseCanvas(patch, nodes, nil); e != nil {
		t.Fatal(e)
	}
	n["title"] = "user"
	if _, e = ReverseCanvas(patch, nodes, nil); e == nil {
		t.Fatal("覆盖用户修改")
	}
	n["title"] = "a"
	n["metadata"] = m{"taskId": "paid"}
	if _, e = ReverseCanvas(patch, nodes, nil); e == nil {
		t.Fatal("撤销收费目标")
	}
}
