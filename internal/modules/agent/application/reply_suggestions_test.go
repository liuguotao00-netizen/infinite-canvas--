package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"mfncanvas/internal/modules/agent/dto"
)

func TestSuggestionReasoningOnlyFence(t *testing.T) {
	ctx := context.Background()
	ports, model, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	run := insertActiveRun(t, svc, nil)
	model.execute = func(in dto.ModelStepInput, onDelta func(kind, delta string)) (dto.ModelStepResult, error) {
		onDelta("reasoning", "思考␞")
		onDelta("reasoning", "隐藏尾部")
		onDelta("text", "普通回复")
		return dto.ModelStepResult{Text: "普通回复", Reasoning: "思考␞隐藏尾部", ResponseItems: []map[string]any{{"type": "reasoning", "summary": []any{map[string]any{"text": "思考␞隐藏尾部"}}}}}, nil
	}
	response, err := svc.HandleModel(ctx, runFenceFromRun(run), dto.BridgeModelRequest{ProtocolVersion: 1, RunID: run.ID})
	if err != nil || response.Text != "普通回复" || response.Reasoning != "思考" || len(model.calls) != 1 {
		t.Fatalf("%+v %v", response, err)
	}
	if err := svc.handleMessageBoundaryEvent(ctx, runFenceFromRun(run), "message_end", map[string]any{"message": map[string]any{"role": "assistant", "stopReason": "stop", "content": []any{map[string]any{"type": "text", "text": response.Text}}}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.completeRun(run.ID, run.LeaseOwner, run.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	fresh, _, err := svc.store.GetRun(ctx, run.ID)
	if err != nil || fresh == nil || runSnapshot(fresh, 0).FinalText != response.Text || len(runSnapshot(fresh, 0).Suggestions) != 0 {
		t.Fatalf("普通回复恢复失败: %v", err)
	}
	events, err := svc.store.ListEventsAfter(ctx, run.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal([]any{response, fresh.StateJSON, events})
	if strings.Contains(string(wire), "␞") || strings.Contains(string(wire), "隐藏尾部") {
		t.Fatal("推理尾部进入 Bridge、Run 状态或事件")
	}
}

func TestSuggestionStreamAndTerminalSnapshot(t *testing.T) {
	ctx := context.Background()
	ports, model, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	run := insertActiveRun(t, svc, nil)
	const raw = `正文␞{"suggestions":[{"text":"请分析源节点内容","nodeId":"n1"},{"text":"请分析失效内容","nodeId":"missing"},{"text":"请自动生成视频"}],"memoryCandidates":[{"text":"电商主图统一采用冷白柔光 3:4 竖版","scope":"canvas","section":"notes","reason":"用户明确要求"}]}`
	model.execute = func(in dto.ModelStepInput, onDelta func(kind, delta string)) (dto.ModelStepResult, error) {
		if !strings.Contains(in.SystemPrompt, "␞") {
			t.Fatal("没有协议")
		}
		for _, delta := range []string{"正", "文␞", `{"suggestions":[{"text":`, `"请分析源节点内容"}]}`} {
			onDelta("text", delta)
		}
		return dto.ModelStepResult{Text: raw, ResponseItems: []map[string]any{{"text": raw}}}, nil
	}
	response, err := svc.HandleModel(ctx, runFenceFromRun(run), dto.BridgeModelRequest{ProtocolVersion: 1, RunID: run.ID, Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"看下"}`)}})
	if err != nil || response.Text != "正文" || len(response.ResponseItems) > 0 || len(model.calls) != 1 {
		t.Fatalf("%+v %v", response, err)
	}
	fresh, _, _ := svc.store.GetRun(ctx, run.ID)
	if len(runSnapshot(fresh, 0).Suggestions) != 0 {
		t.Fatal("运行中提前发布")
	}
	if err := svc.handleMessageBoundaryEvent(ctx, runFenceFromRun(run), "message_end", map[string]any{"message": map[string]any{"role": "assistant", "stopReason": "stop", "content": []any{map[string]any{"type": "text", "text": "正文"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.completeRun(run.ID, run.LeaseOwner, run.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	fresh, _, _ = svc.store.GetRun(ctx, run.ID)
	snapshot, err := svc.snapshotWithProjection(ctx, fresh)
	if err != nil || snapshot.FinalText != "正文" || strings.Join(snapshot.Suggestions, ",") != "请分析源节点内容" {
		t.Fatalf("%+v %v", snapshot, err)
	}
	events, err := svc.store.ListEventsAfter(ctx, run.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	completed := false
	for _, event := range events {
		b, _ := json.Marshal(event)
		if strings.Contains(string(b), "␞") || strings.Contains(string(b), "请分析失效内容") {
			t.Fatalf("泄露: %s", b)
		}
		if strings.Contains(string(b), "请分析源节点内容") {
			if !strings.Contains(string(b), "run_completed") {
				t.Fatalf("提前发布: %s", b)
			}
			completed = true
		}
	}
	if !completed {
		t.Fatal("缺少终态事件")
	}
}
