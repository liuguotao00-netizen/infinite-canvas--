package agentadapters

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	generation "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/shared/userprincipal"
)

type fakeDirectTextGeneration struct {
	mu       sync.Mutex
	requests []generationdto.DirectTextStepRequest
	deltas   []struct{ kind, delta string }
	result   *generationdto.DirectTextStepResult
	err      error
}

func (f *fakeDirectTextGeneration) ExecuteDirectTextStep(
	_ context.Context,
	_ userprincipal.Actor,
	req generationdto.DirectTextStepRequest,
	onDelta func(kind, delta string),
) (*generationdto.DirectTextStepResult, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	deltas := append([]struct{ kind, delta string }(nil), f.deltas...)
	res := f.result
	err := f.err
	f.mu.Unlock()
	if onDelta != nil {
		for _, item := range deltas {
			onDelta(item.kind, item.delta)
		}
	}
	return res, err
}

func TestModelStepAdapterStreamsDirectlyWithoutTasks(t *testing.T) {
	gen := &fakeDirectTextGeneration{
		deltas: []struct{ kind, delta string }{
			{kind: "reasoning", delta: "思"},
			{kind: "text", delta: "答"},
			{kind: "text", delta: "案"},
		},
		result: &generationdto.DirectTextStepResult{
			Text:           "最终",
			Reasoning:      "想",
			BillingOrderID: "bo-direct-1",
			ToolCalls: []protocol.AgentToolCall{
				{ID: "call-1", Name: "get_canvas_summary", Arguments: `{}`},
			},
			Usage: map[string]any{"prompt_tokens": float64(42)},
		},
	}
	adapter := ModelStepAdapter{Generation: gen}
	var kinds, chunks []string
	input := agentdto.ModelStepInput{
		UserID: "u1", RunID: "run-1", ProjectID: "proj-1", Step: 1, Attempt: 1,
		IdempotencyKey: "idem-direct-1",
		Model:          agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "text-model", Config: map[string]any{"channelId": "ch-1", "model": "text-model"}},
		Messages:       []map[string]any{{"role": "user", "content": "你好"}},
	}
	result, err := adapter.ExecuteTextStep(context.Background(), input, func(kind, delta string) {
		kinds = append(kinds, kind)
		chunks = append(chunks, delta)
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "bo-direct-1" || result.Text != "最终" || result.Reasoning != "想" {
		t.Fatalf("unexpected direct result: %+v", result)
	}
	if len(kinds) != 3 || kinds[0] != "reasoning" || chunks[1] != "答" || chunks[2] != "案" {
		t.Fatalf("unexpected streamed deltas: kinds=%v chunks=%v", kinds, chunks)
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].ID != "call-1" || string(result.ToolCalls[0].Arguments) != "{}" {
		t.Fatalf("tool calls missing: %+v", result.ToolCalls)
	}
	if len(gen.requests) != 1 || gen.requests[0].Operation != "agent_text" || gen.requests[0].ChannelID != "ch-1" || gen.requests[0].Model != "text-model" {
		t.Fatalf("unexpected request: %+v", gen.requests)
	}
}

func TestModelStepAdapterLogicalModelStripsPinnedRouteKeys(t *testing.T) {
	gen := &fakeDirectTextGeneration{
		result: &generationdto.DirectTextStepResult{Text: "ok", BillingOrderID: "bo-lm-1"},
	}
	adapter := ModelStepAdapter{Generation: gen}
	_, err := adapter.ExecuteTextStep(context.Background(), agentdto.ModelStepInput{
		UserID: "u1", RunID: "run-lm", Step: 1, Attempt: 1,
		Model: agentdto.ResolvedModelInfo{
			LogicalModelID: "lm-1",
			ChannelID:      "ch-pinned",
			ModelKey:       "m-pinned",
			Config: map[string]any{
				"channelId": "ch-pinned", "model": "m-pinned", "priceTierId": "tier-1", "customFlag": true,
			},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := gen.requests[0]
	if req.LogicalModelID != "lm-1" || req.ChannelID != "" || req.Model != "" {
		t.Fatalf("logical model request should not pin channel/model: %+v", req)
	}
	cfg := req.Config
	if _, hasCh := cfg["channelId"]; hasCh {
		t.Fatalf("channelId must be stripped for logical model routing: %+v", cfg)
	}
	if _, hasTier := cfg["priceTierId"]; hasTier {
		t.Fatalf("priceTierId must be stripped for logical model routing: %+v", cfg)
	}
	if cfg["customFlag"] != true {
		t.Fatalf("non-route config keys must be preserved: %+v", cfg)
	}
}

func TestModelStepAdapterPreservesExecutionFactsAndZeroInputTokens(t *testing.T) {
	hundred := int64(100)
	gen := &fakeDirectTextGeneration{
		result: &generationdto.DirectTextStepResult{
			Text: "ok", Wire: "chat_completions", ContextWindow: 128000, MaxOutputTokens: 16384, InputTokens: &hundred,
			Usage: map[string]any{"prompt_tokens": float64(100)},
		},
	}
	input := agentdto.ModelStepInput{
		UserID: "u1", RunID: "run-exec", Step: 1, Attempt: 1,
		Model: agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "text-model", Config: map[string]any{"channelId": "ch-1", "model": "text-model"}},
	}
	result, err := (ModelStepAdapter{Generation: gen}).ExecuteTextStep(context.Background(), input, nil)
	if err != nil || result.Text != "ok" {
		t.Fatalf("执行失败: %+v err=%v", result, err)
	}
	if result.InputTokens == nil || *result.InputTokens != 100 || result.ContextWindow != 128000 || result.MaxOutputTokens != 16384 || result.Wire != "chat_completions" {
		t.Fatalf("执行事实未透传: %+v", result)
	}

	zeroVal := int64(0)
	zeroRes, err := (ModelStepAdapter{Generation: &fakeDirectTextGeneration{
		result: &generationdto.DirectTextStepResult{Text: "zero", ContextWindow: 128000, MaxOutputTokens: 4096, InputTokens: &zeroVal},
	}}).ExecuteTextStep(context.Background(), input, nil)
	if err != nil || zeroRes.InputTokens == nil || *zeroRes.InputTokens != 0 {
		t.Fatalf("真实零输入必须保留为指针零: %+v err=%v", zeroRes, err)
	}

	missingRes, err := (ModelStepAdapter{Generation: &fakeDirectTextGeneration{
		result: &generationdto.DirectTextStepResult{Text: "missing", ContextWindow: 128000},
	}}).ExecuteTextStep(context.Background(), input, nil)
	if err != nil || missingRes.InputTokens != nil {
		t.Fatalf("缺失供应商输入必须保持 nil: %+v err=%v", missingRes, err)
	}
}

func TestModelStepAdapterStableClientTaskIDAndTurnBudget(t *testing.T) {
	gen := &fakeDirectTextGeneration{
		result: &generationdto.DirectTextStepResult{Text: "分析结果"},
	}
	adapter := ModelStepAdapter{Generation: gen}
	_, err := adapter.ExecuteTextStep(context.Background(), agentdto.ModelStepInput{
		UserID: "u1", RunID: "run-1", ProjectID: "p1", Step: 7, Attempt: 1,
		IdempotencyKey: "video-analysis:batch-7", ClientTaskID: "va-0123456789abcdef",
		AgentTurnID: "turn-1", MaxCredits: 150,
		Model:    agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "vision", Config: map[string]any{"channelId": "ch-1", "model": "vision"}},
		Messages: []map[string]any{{"role": "user", "content": "分析"}},
		Metadata: map[string]any{"source": "video_analysis"},
	}, nil)
	if err != nil || len(gen.requests) != 1 {
		t.Fatalf("execute text step: %v requests=%d", err, len(gen.requests))
	}
	req := gen.requests[0]
	if req.ClientTaskID != "va-0123456789abcdef" || req.Operation != "video_analysis" || req.AgentTurnID != "turn-1" || req.MaxCreditsMicrocredits != 150_000_000 {
		t.Fatalf("视频分析批次上下文/预算未透传: %+v", req)
	}
	long := strings.Repeat("x", 100)
	gen.requests = nil
	_, _ = adapter.ExecuteTextStep(context.Background(), agentdto.ModelStepInput{
		UserID: "u1", RunID: "run-1", ProjectID: "p1", Step: 1, Attempt: 1,
		IdempotencyKey: "video-analysis:long", ClientTaskID: long,
		Model:    agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "vision", Config: map[string]any{"channelId": "ch-1", "model": "vision"}},
		Messages: []map[string]any{{"role": "user", "content": "分析"}},
	}, nil)
	if len(gen.requests) != 1 || len(gen.requests[0].ClientTaskID) != 80 {
		t.Fatalf("ClientTaskID 必须截断到 80 字符: %+v", gen.requests)
	}
}

func TestModelStepAdapterErrorClassificationAndCancel(t *testing.T) {
	budgetErr := kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "预算不足")
	res, err := (ModelStepAdapter{Generation: &fakeDirectTextGeneration{err: budgetErr}}).ExecuteTextStep(context.Background(), agentdto.ModelStepInput{
		UserID: "u1", RunID: "r1", Step: 1, Attempt: 1,
		Model: agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "m1"},
	}, nil)
	if err != nil || res.ErrorCode != string(kernel.ReasonAgentBudgetExceeded) || res.Retryable {
		t.Fatalf("business error should map cleanly: res=%+v err=%v", res, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = (ModelStepAdapter{Generation: &fakeDirectTextGeneration{err: context.Canceled}}).ExecuteTextStep(ctx, agentdto.ModelStepInput{
		UserID: "u1", RunID: "r1", Step: 1, Attempt: 1,
		Model: agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "m1"},
	}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context must propagate error: %v", err)
	}
}

func TestBridgeToolCallsFromProtocolPreservesRawArgumentsAndErrors(t *testing.T) {
	calls := bridgeToolCallsFromProtocol([]protocol.AgentToolCall{
		{ID: "call-bad", Name: "get_node", Arguments: "{broken"},
		{ID: "call-arr", Name: "get_node", Arguments: "[1]"},
		{ID: "call-ok", Name: "get_canvas_summary", Arguments: "{}"},
		{ID: "", Name: "", Arguments: ""},
	})
	if len(calls) != 4 {
		t.Fatalf("expected 4 preserved native calls, got %d: %+v", len(calls), calls)
	}
	if calls[0].ArgumentsError != "invalid_json" || calls[0].ArgumentsRaw != "{broken" || len(calls[0].Arguments) != 0 {
		t.Fatalf("bad json must not become empty object: %+v", calls[0])
	}
	if calls[1].ArgumentsError != "not_object" || len(calls[1].Arguments) != 0 {
		t.Fatalf("non-object must be flagged: %+v", calls[1])
	}
	if calls[2].ArgumentsError != "" || string(calls[2].Arguments) != "{}" {
		t.Fatalf("valid call arguments lost: %+v", calls[2])
	}
	if calls[3].ID != "" || calls[3].Name != "" {
		t.Fatalf("empty identity must be preserved for structural rejection: %+v", calls[3])
	}
}

func TestModelStepAdapterNormalizesTypedMultimodalContentAndLastUserText(t *testing.T) {
	gen := &fakeDirectTextGeneration{
		result: &generationdto.DirectTextStepResult{Text: "已识别"},
	}
	adapter := ModelStepAdapter{Generation: gen}
	typedParts := []map[string]any{
		{"type": "text", "text": "看看这张图"},
		{"type": "image_url", "image_url": map[string]any{"url": "resource:img-typed-1"}},
	}
	_, err := adapter.ExecuteTextStep(context.Background(), agentdto.ModelStepInput{
		UserID: "u1", RunID: "run-mm", Step: 1, Attempt: 1,
		Model: agentdto.ResolvedModelInfo{ChannelID: "ch-1", ModelKey: "vision"},
		Messages: []map[string]any{
			{"role": "user", "content": typedParts},
		},
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteTextStep: %v", err)
	}
	if len(gen.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(gen.requests))
	}
	req := gen.requests[0]
	if req.Prompt != "看看这张图" {
		t.Fatalf("Prompt = %q, want 看看这张图", req.Prompt)
	}
	normalized, ok := req.Messages[0].Content.([]any)
	if !ok || len(normalized) != 2 {
		t.Fatalf("Message.Content = %T, want []any len=2", req.Messages[0].Content)
	}
}

func TestMediaAdapterFreePriceAndActiveTaskLimit(t *testing.T) {
	freePrice := mediaPriceFromTaskPrice(generationapp.TaskPrice{BillingMode: "FREE"})
	if !freePrice.Free {
		t.Fatal("expected Free=true when BillingMode is FREE")
	}
	paidPrice := mediaPriceFromTaskPrice(generationapp.TaskPrice{BillingMode: "fixed_request"})
	if paidPrice.Free {
		t.Fatal("expected Free=false for paid BillingMode")
	}

	var budget agentdto.ActiveTaskBudgetPort = MediaAdapter{}
	limit, err := budget.ActiveTaskLimit(context.Background())
	if err != nil || limit != generation.MaxConcurrentTasks {
		t.Fatalf("ActiveTaskLimit = (%d, %v), want (%d, nil)", limit, err, generation.MaxConcurrentTasks)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := budget.ActiveTaskLimit(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("ActiveTaskLimit(canceled) err = %v, want context.Canceled", err)
	}
}
