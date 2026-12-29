package application

import (
	"context"
	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"sync"
	"testing"
)

func TestAgentEffectiveConfigReachesTask(t *testing.T) {
	_, _, catalog, canvas, media, _ := newTestPorts()
	registry := tools.NewRegistry(canvas, catalog, nil, media, nil, nil, nil)
	audio := false
	ctx := &tools.ExecContext{Ctx: context.Background(), UserID: "u", RunID: "r", ProjectID: "p", CallID: "config",
		Selection: agentdto.ModelSelection{Media: map[string]agentdto.MediaPreference{"video": {LogicalModelID: "selected", Size: "9:16", Vquality: "1080p", Seconds: 5, GenerateAudio: &audio}}}}
	catalog.preflight = func(input map[string]any) (map[string]any, error) {
		if input["logicalModelId"] != "selected" || input["size"] != "9:16" || input["vquality"] != "1080p" || input["seconds"] != 5 || input["generateAudio"] != false {
			t.Fatalf("预检参数错误: %v", input)
		}
		return map[string]any{"ok": true, "selection": map[string]any{"kind": "logical", "logicalModelId": "selected"}, "normalized": map[string]any{"size": input["size"], "vquality": input["vquality"], "videoSeconds": input["seconds"], "generateAudio": input["generateAudio"]}}, nil
	}
	out, _, err := registry.Execute(ctx, "generate_video", map[string]any{"prompt": "test", "sourceNodeIds": []any{}})
	if err != nil || len(media.requests) != 1 {
		t.Fatalf("未提交: %+v %v", out, err)
	}
	req := media.requests[0]
	if req.Selection.LogicalModelID != "selected" || req.Options["generateAudio"] != false || req.Options["size"] != "9:16" || req.Options["vquality"] != "1080p" || req.Options["videoSeconds"] != 5 {
		t.Fatalf("下发参数错误: %+v", req)
	}
}

func TestAgentDirectMediaWriteStampsDeliveryReceipt(t *testing.T) {
	_, _, catalog, canvas, media, _ := newTestPorts()
	registry := tools.NewRegistry(canvas, catalog, nil, media, nil, nil, nil)
	canvas.project.Nodes = nil
	ctx := &tools.ExecContext{Ctx: context.Background(), UserID: "u", RunID: "r", ProjectID: "p", CallID: "receipt"}
	out, _, err := registry.Execute(ctx, "generate_image", map[string]any{"prompt": "交付回执", "sourceNodeIds": []any{}})
	if err != nil || out["ok"] != true || out["status"] != "success" {
		t.Fatalf("媒体写回失败: %+v %v", out, err)
	}
	nodeID, _ := out["nodeId"].(string)
	snapshot, err := canvas.GetProject(context.Background(), "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	var node map[string]any
	for _, candidate := range snapshot.Nodes {
		if stringValue(candidate["id"]) == nodeID {
			node = candidate
			break
		}
	}
	metadata, _ := node["metadata"].(map[string]any)
	receipt, _ := metadata["deliveryReceipt"].(map[string]any)
	if receipt["sourceKind"] != "task" || receipt["taskId"] != "task-media-1" || receipt["targetNodeId"] != nodeID || receipt["intent"] != "replace" || receipt["resourceKey"] != "sk-media" {
		t.Fatalf("交付回执错误: %+v", receipt)
	}
	if key, _ := receipt["receiptKey"].(string); key != "task|task-media-1|0|replace|"+nodeID+"||sk-media" {
		t.Fatalf("交付回执键错误: %s", key)
	}
}

func TestMediaConcurrentClaimAndRepair(t *testing.T) {
	_, _, catalog, canvas, media, _ := newTestPorts()
	registry := tools.NewRegistry(canvas, catalog, nil, media, nil, nil, nil)
	canvas.project.Nodes = []map[string]any{{"id": "n", "type": "image", "metadata": map[string]any{"status": "idle"}}}
	exec := func(id string, onCreate func(string)) map[string]any {
		ctx := &tools.ExecContext{Ctx: context.Background(), UserID: "u", RunID: "r", ProjectID: "p", CallID: id, OnTaskCreated: onCreate}
		out, _, err := registry.Execute(ctx, "generate_image", map[string]any{"nodeId": "n", "prompt": "test", "sourceNodeIds": []any{}})
		if err != nil {
			t.Error(err)
		}
		return out
	}
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() { defer wg.Done(); <-gate; exec(id, nil) }()
	}
	close(gate)
	wg.Wait()
	if len(media.requests) != 1 {
		t.Fatalf("提交次数 %d", len(media.requests))
	}
	attempt := media.requests[0].ClientTaskID
	canvas.project.Nodes[0]["metadata"] = map[string]any{"status": "loading", "clientTaskId": attempt}
	repaired := exec("repair", nil)
	if repaired["ok"] != true || repaired["submitted"] != false || len(media.requests) != 1 {
		t.Fatalf("写回修复错误: %+v", repaired)
	}
	canvas.project.Nodes[0]["metadata"] = map[string]any{"status": "idle"}
	late := exec("late", func(string) {
		canvas.mu.Lock()
		defer canvas.mu.Unlock()
		canvas.project.Nodes[0]["metadata"] = map[string]any{"status": "loading", "clientTaskId": "other"}
	})
	if late["code"] != "canvas_writeback_failed" || late["taskId"] == "" {
		t.Fatalf("迟到写入: %+v", late)
	}
	canvas.project.Nodes[0]["metadata"] = map[string]any{"status": "idle"}
	removed := exec("removed", func(string) { canvas.mu.Lock(); defer canvas.mu.Unlock(); canvas.project.Nodes = nil })
	if removed["code"] != "canvas_writeback_failed" || removed["taskId"] == "" {
		t.Fatalf("目标删除: %+v", removed)
	}
}

func TestDeliveredMediaKeepsReceiptAndRecoverableResultWhenTargetBlocked(t *testing.T) {
	_, _, catalog, canvas, media, _ := newTestPorts()
	registry := tools.NewRegistry(canvas, catalog, nil, media, nil, nil, nil)
	attempt := "agent-attempt"
	media.requests = append(media.requests, agentdto.MediaTaskRequest{UserID: "u", ProjectID: "p", NodeID: "n1", ClientTaskID: attempt})
	execCtx := &tools.ExecContext{Ctx: context.Background(), UserID: "u", RunID: "r", ProjectID: "p", CallID: "delivered"}
	check := func(name string, out map[string]any, wantCode string) {
		t.Helper()
		if out["code"] != wantCode || out["taskId"] != "task-media-1" {
			t.Fatalf("%s: unexpected result %+v", name, out)
		}
		if out["submitted"] != false || out["retryable"] != false {
			t.Fatalf("%s: must not resubmit: %+v", name, out)
		}
		if out["content"] != "/api/resources/r/file" {
			t.Fatalf("%s: missing recoverable media: %+v", name, out)
		}
		receipt, ok := out["deliveryReceipt"].(map[string]any)
		if !ok || receipt["taskId"] != "task-media-1" || receipt["targetNodeId"] != "n1" || receipt["intent"] != "replace" {
			t.Fatalf("%s: missing delivery receipt: %+v", name, out["deliveryReceipt"])
		}
		if fact, ok := out["materialization"].(map[string]any); !ok || fact["materialized"] != 1 {
			t.Fatalf("%s: missing materialization fact: %+v", name, out["materialization"])
		}
		if wb, ok := out["writeback"].(map[string]any); !ok || wb["state"] != "failed" {
			t.Fatalf("%s: writeback should stay failed: %+v", name, out["writeback"])
		}
	}
	// 目标锁定：不能覆盖节点，结果与回执保留。
	canvas.project.Nodes = []map[string]any{{"id": "n1", "type": "image", "metadata": map[string]any{
		"status": "loading", "clientTaskId": attempt, "taskId": "task-media-1", "locked": true, "content": "keep",
	}}}
	out, _, err := registry.ReconcileMedia(execCtx, "n1", attempt, "task-media-1")
	if err != nil {
		t.Fatal(err)
	}
	check("locked", out, "node_locked")
	if snapshot, _ := canvas.GetProject(context.Background(), "u", "p"); snapshot.Nodes[0]["metadata"].(map[string]any)["content"] != "keep" {
		t.Fatalf("locked node must not be overwritten: %+v", snapshot.Nodes[0])
	}
	// 换源：节点已绑定其他尝试，不覆盖且保留真实回执。
	canvas.project.Nodes = []map[string]any{{"id": "n1", "type": "image", "metadata": map[string]any{
		"status": "loading", "clientTaskId": "other-attempt", "taskId": "task-media-1",
	}}}
	out, _, err = registry.ReconcileMedia(execCtx, "n1", attempt, "task-media-1")
	if err != nil {
		t.Fatal(err)
	}
	check("ownership_changed", out, "ownership_changed")
	// 目标删除：结果仍可从任务与回执恢复，不重建任务。
	canvas.project.Nodes = nil
	out, _, err = registry.ReconcileMedia(execCtx, "n1", attempt, "task-media-1")
	if err != nil {
		t.Fatal(err)
	}
	check("node_removed", out, "node_removed")
	// 复用已锁定节点不创建新任务，不重复扣费。
	canvas.project.Nodes = []map[string]any{{"id": "n1", "type": "image", "metadata": map[string]any{"status": "idle", "locked": true}}}
	out, _, err = registry.Execute(execCtx, "generate_image", map[string]any{"nodeId": "n1", "prompt": "重试", "sourceNodeIds": []any{}})
	if err != nil || out["code"] != "node_locked" || out["submitted"] != false {
		t.Fatalf("locked reuse: %+v %v", out, err)
	}
	if len(media.requests) != 1 {
		t.Fatalf("reconcile must never create a new task: %d", len(media.requests))
	}
}
