package application

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/dto"
)

func TestWorkProgressFromApprovedReceipt(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	scope := dto.WorkRequest{Project: "p1", Conversation: "c1"}
	read := func() dto.WorkSnapshot {
		t.Helper()
		out, err := svc.ConversationWork(ctx, "u1", scope, "read")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	call := func(id, name, args string) dto.BridgeToolResponse {
		t.Helper()
		out, err := svc.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: id, Name: name, Arguments: json.RawMessage(args)})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	proposal := call("plan", "set_agent_state", `{"phase":"complete","steps":[{"id":"one","title":"创建正文","stage":"canvas","tool":"create_text_node"},{"id":"two","title":"后续编辑","stage":"canvas","tool":"update_node","depends":["one"]}]}`)
	if proposal.IsError {
		t.Fatal(proposal.Details)
	}
	out := read()
	if len(out.Steps) != 2 || out.Steps[0].State != "ready" || out.Steps[1].State != "blocked" {
		t.Fatal(out)
	}
	if response := call("blocked", "update_node", `{"nodeId":"n1","title":"过早写入"}`); response.Details["code"] != "step_blocked" {
		t.Fatal(response.Details)
	}
	if _, e := svc.StagePlatformCall(ctx, "u1", dto.PlatformCall{ProjectID: "p1", ConversationID: "c1", Execution: "codex-turn", CallID: "blocked-codex", Name: "update_node", Args: map[string]any{"nodeId": "n1", "title": "过早写入"}}); e == nil {
		t.Fatal("Codex 绕过步骤依赖")
	}
	call("draft", "create_text_node", `{"title":"正文","content":"内容","sourceNodeIds":[]}`)
	if out = read(); out.Steps[0].State != "waiting_approval" || out.Steps[1].State != "blocked" {
		t.Fatal(out)
	}
	approveStage(t, svc, "canvas")
	if out = read(); out.Steps[0].State != "completed" || out.Steps[0].Product == "" || out.Steps[1].State != "ready" {
		t.Fatal(out)
	}
	cards, readErr := svc.ListActions(ctx, "u1", "p1", "c1")
	if readErr != nil || len(cards) != 1 || cards[0].Intent.StepID != "one" || cards[0].Attempt.StepID != "one" || cards[0].Intent.StepVersion != 1 || cards[0].Attempt.StepVersion != 1 {
		t.Fatal("步骤未绑定", cards, readErr)
	}
	if out.Facts == nil || len(out.Facts.Decisions) != 1 || !out.Facts.Decisions[0].Current {
		t.Fatal("事实与画布不符", out.Facts)
	}
	product, intent := out.Steps[0].Product, out.Steps[0].Intent
	revision := scope
	revision.Version = out.Version
	revision.Steps = []dto.WorkStep{
		{ID: "one", Title: "已确认正文", Stage: "canvas", Tool: "create_text_node"},
		{ID: "three", Title: "另建正文", Stage: "canvas", Tool: "create_text_node", Depends: []string{"one"}},
	}
	updated, updateErr := svc.ConversationWork(ctx, "u1", revision, "propose")
	if updateErr != nil || len(updated.Steps) != 3 || updated.Steps[0].Product != product || updated.Steps[0].Intent != intent || updated.Steps[0].Title != "已确认正文" || updated.Steps[1].ID != "two" || updated.Steps[2].State != "ready" {
		t.Fatalf("修订丢失原产物或误用旧回执：%+v %v", updated, updateErr)
	}
	if _, err := svc.ConversationWork(ctx, "u1", revision, "propose"); err == nil {
		t.Fatal("允许旧版本覆盖新计划")
	}
	revision.Version = updated.Version
	revision.Steps = []dto.WorkStep{{ID: "one", Title: "替换动作", Stage: "canvas", Tool: "delete_node"}}
	if _, err := svc.ConversationWork(ctx, "u1", revision, "propose"); err == nil {
		t.Fatal("允许替换已完成步骤的动作")
	}
	if refreshed := read(); refreshed.Steps[0].Product != product || refreshed.Version != updated.Version {
		t.Fatal("刷新未恢复修订后的产物", refreshed)
	}
	if len(media.requests) != 0 {
		t.Fatal("计划触发付费")
	}
	other, err := svc.ConversationWork(ctx, "u1", dto.WorkRequest{Project: "p1", Conversation: "other"}, "read")
	if err != nil || other.Version != 0 {
		t.Fatal(other, err)
	}
	bad := dto.WorkRequest{Project: "p1", Conversation: "other", Steps: []dto.WorkStep{{ID: "a", Title: "a", Stage: "canvas", Tool: "update_node", Depends: []string{"a"}}}}
	if _, err = svc.ConversationWork(ctx, "u1", bad, "propose"); err == nil {
		t.Fatal("循环依赖未拒绝")
	}
}

func TestWorkFormSingleConsumptionAndExpiry(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	sql, _ := db.DB()
	sql.SetMaxOpenConns(1)
	ctx := t.Context()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{"id": "asset-node", "metadata": map[string]any{"assetId": "asset-1", "status": "success"}})
	min, max := 1.0, 5.0
	d := dto.WorkRequest{Project: "p1", Conversation: "c1", Runtime: "external", Execution: "assistant-work", CallID: "call-work-1", Fields: []dto.WorkField{{ID: "title", Label: "标题", Kind: "text"}, {ID: "size", Label: "规格", Kind: "parameter", Min: &min, Max: &max}, {ID: "pick", Label: "选择", Kind: "multiple", Options: []string{"a", "b"}}, {ID: "ref", Label: "素材", Kind: "asset"}}}
	out, err := svc.ConversationWork(ctx, "u1", d, "propose")
	if err != nil {
		t.Fatal(err)
	}
	answer := dto.WorkRequest{Project: "p1", Conversation: "c1", Version: out.Version, WaitingCallID: out.Waiting.ID, FormVersion: out.Form.Version, FormID: out.Form.ID, Answers: map[string]json.RawMessage{"title": json.RawMessage(`"test"`), "size": json.RawMessage(`3`), "pick": json.RawMessage(`["b"]`), "ref": json.RawMessage(`"foreign"`)}}
	if _, err = svc.ConversationWork(ctx, "u1", answer, "answer"); err == nil {
		t.Fatal("接受不属于画布的素材")
	}
	answer.Answers["ref"] = json.RawMessage(`"asset-node"`)
	var wg sync.WaitGroup
	var wins atomic.Int32
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := svc.ConversationWork(ctx, "u1", answer, "answer"); e == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	out, err = svc.ConversationWork(ctx, "u1", dto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	// 同答重复提交按幂等重放返回成功，但表单只消费一次、版本只推进一次。
	if err != nil || wins.Load() == 0 || out.Version != 2 || out.Form.State != "answered" || string(out.Form.Answers["size"]) != "3" || len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatal(out, err, wins.Load())
	}
	d.Version = out.Version
	if _, err = svc.ConversationWork(ctx, "u1", d, "propose"); err == nil {
		t.Fatal("相同确认点已由用户回答，不应再次询问")
	}
	nextFields := dto.WorkRequest{Project: "p1", Conversation: "c1", Version: out.Version, Runtime: "external", Execution: "assistant-work", CallID: "call-work-2", Fields: []dto.WorkField{{ID: "title2", Label: "第二标题", Kind: "text"}}}
	out, err = svc.ConversationWork(ctx, "u1", nextFields, "propose")
	if err != nil {
		t.Fatal(err)
	}
	answer.WaitingCallID = out.Waiting.ID
	out.Form.Expires = time.Now().Add(-time.Hour)
	out.Version++
	ok, err := svc.store.SaveWork(ctx, "u1", "p1", "c1", out)
	if err != nil || !ok {
		t.Fatal(err)
	}
	answer.Version = out.Version
	answer.FormID = out.Form.ID
	answer.FormVersion = out.Form.Version
	answer.Answers = map[string]json.RawMessage{"title2": json.RawMessage(`"expired"`)}
	if _, err = svc.ConversationWork(ctx, "u1", answer, "answer"); err == nil {
		t.Fatal("接受过期回答")
	}
}
