package application

import (
	"encoding/json"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func TestProjectCheckpointDeterministicPersistedAndSeparated(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()

	// 完成一次画布审批与一次待审批，再提交等待表单。
	if resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "draft", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"正文","content":"内容","sourceNodeIds":[]}`)}); err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("草稿提案失败: %+v err=%v", resp, err)
	}
	approveStage(t, svc, "canvas")
	if resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "edit", Name: "update_node",
		Arguments: json.RawMessage(`{"nodeId":"n1","title":"待确认标题"}`)}); err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("待审批提案失败: %+v err=%v", resp, err)
	}
	formResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "form", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"mood","label":"风格","kind":"single","options":["冷色","暖色"]}]}`)})
	if err != nil || formResp.Details["waitingCallId"] == "" {
		t.Fatalf("表单等待调用失败: %+v err=%v", formResp, err)
	}
	memoryBefore, err := svc.Memory().Document(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	var memoryRevBefore, piBefore int64
	_ = db.Model(&agentmodel.AgentMemoryRevision{}).Where("user_id=?", "u1").Count(&memoryRevBefore).Error
	_ = db.Model(&agentmodel.AgentPiSession{}).Count(&piBefore).Error

	scope := agentdto.WorkRequest{Project: "p1", Conversation: "c1"}
	first, err := svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || first.Checkpoint == nil {
		t.Fatalf("检查点缺失: %+v err=%v", first, err)
	}
	cp := first.Checkpoint
	if cp.CanvasRevision != canvas.project.Revision || len(cp.Decisions) < 2 || len(cp.Confirmed) < 1 || len(cp.UnansweredForms) != 1 || len(cp.WaitingCalls) != 3 {
		t.Fatalf("检查点事实不完整: %+v", cp)
	}
	if len(cp.Objects) == 0 || len(cp.TaskIDs) != 0 {
		t.Fatalf("对象版本或任务事实异常: %+v", cp)
	}
	row, found, err := svc.store.GetProjectCheckpoint(ctx, "u1", "p1", "c1")
	if err != nil || !found || row == nil || row.Hash != cp.Hash || row.Version < 1 {
		t.Fatalf("检查点未持久化或哈希不一致: row=%+v found=%v err=%v cp=%+v", row, found, err, cp)
	}
	second, err := svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || second.Checkpoint == nil || second.Checkpoint.Hash != cp.Hash || second.Checkpoint.Version != row.Version {
		t.Fatalf("检查点不确定: first=%+v second=%+v err=%v", cp, second.Checkpoint, err)
	}
	rowAfterRead, _, _ := svc.store.GetProjectCheckpoint(ctx, "u1", "p1", "c1")
	if rowAfterRead.Version != row.Version {
		t.Fatalf("只读查询隐式写入检查点: %d -> %d", row.Version, rowAfterRead.Version)
	}
	memoryAfter, _ := svc.Memory().Document(ctx, "u1")
	var memoryRevAfter, piAfter int64
	_ = db.Model(&agentmodel.AgentMemoryRevision{}).Where("user_id=?", "u1").Count(&memoryRevAfter).Error
	_ = db.Model(&agentmodel.AgentPiSession{}).Count(&piAfter).Error
	if memoryBefore.Hash != memoryAfter.Hash || memoryRevBefore != memoryRevAfter || piBefore != piAfter {
		t.Fatal("检查点不得写入长期记忆或 Pi JSONL")
	}
	// 恢复时重查真实版本：画布变化后检查点对象版本与画布 revision 同步更新，而非沿用旧摘要。
	canvas.mu.Lock()
	canvas.project.Revision++
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{"id": "n2", "type": "image", "metadata": map[string]any{"status": "success", "taskId": "task-x"}})
	canvas.mu.Unlock()
	refreshed, err := svc.ConversationWork(ctx, "u1", scope, "read")
	if err != nil || refreshed.Checkpoint == nil || refreshed.Checkpoint.CanvasRevision != canvas.project.Revision || refreshed.Checkpoint.Hash == cp.Hash {
		t.Fatalf("恢复未重查真实版本: %+v err=%v", refreshed.Checkpoint, err)
	}
	foundObject := false
	for _, object := range refreshed.Checkpoint.Objects {
		if object.ID == "n2" && object.TaskID == "task-x" {
			foundObject = true
		}
	}
	if !foundObject {
		t.Fatalf("新对象版本缺失: %+v", refreshed.Checkpoint.Objects)
	}
}

func TestCompactionFailurePreservesCheckpointFacts(t *testing.T) {
	ports, model, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	if resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "form-compact", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"mode","label":"模式","kind":"text"}]}`)}); err != nil || resp.Details["waitingCallId"] == "" {
		t.Fatalf("表单等待调用失败: %+v err=%v", resp, err)
	}
	event := json.RawMessage(`{"type":"compaction_end","reason":"threshold","aborted":false,"errorMessage":"summarizer unavailable"}`)
	if err := svc.HandleEvent(ctx, testFence(testRunID), agentdto.BridgeEventRequest{ProtocolVersion: 1, RunID: testRunID, Event: event}); err != nil {
		t.Fatal(err)
	}
	var compaction map[string]any
	for _, item := range eventsForRun(t, svc, testRunID) {
		if item.Kind == agentdto.EventCompaction {
			if err := json.Unmarshal([]byte(item.PayloadJSON), &compaction); err != nil {
				t.Fatal(err)
			}
		}
	}
	if compaction["factsPreserved"] != true || compaction["compactionFailed"] != true || stringValue(compaction["checkpointHash"]) == "" {
		t.Fatalf("压缩失败未保留确定事实: %+v", compaction)
	}
	row, found, err := svc.store.GetProjectCheckpoint(ctx, "u1", "p1", "c1")
	if err != nil || !found || row == nil || !strings.Contains(row.PayloadJSON, `"unansweredForms"`) || !strings.Contains(row.PayloadJSON, `"waitingCalls"`) {
		t.Fatalf("压缩失败后检查点丢失待答表单: %+v found=%v err=%v", row, found, err)
	}
	// 后续模型步仍注入确定性检查点，且压缩失败不改变 Run 活动状态。
	before := len(model.snapshot())
	_, err = svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := model.snapshot()
	if len(calls) != before+1 {
		t.Fatalf("模型调用次数异常: %d", len(calls))
	}
	prompt := calls[len(calls)-1].SystemPrompt
	if !strings.Contains(prompt, "项目事实检查点") || !strings.Contains(prompt, "unansweredForms") || !strings.Contains(prompt, "摘要不代表批准") {
		t.Fatalf("模型步未注入检查点事实: %.500s", prompt)
	}
	run, foundRun, _ := svc.store.GetRun(ctx, testRunID)
	if !foundRun || run.Status != agentdto.RunStatusRunning {
		t.Fatalf("压缩失败不应关闭 Run: %+v", run)
	}
}
