package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

type countingTokenCounter struct {
	mu    sync.Mutex
	calls int
	chars int
}

func (c *countingTokenCounter) CountText(text string) agentservice.TokenCount {
	c.mu.Lock()
	c.calls++
	c.chars += utf8.RuneCountInString(text)
	c.mu.Unlock()
	return agentservice.TokenCount{Tokens: float64(utf8.RuneCountInString(text)), Method: "test", Available: true}
}

func (c *countingTokenCounter) snapshot() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls, c.chars
}

func allEventsForRun(t *testing.T, svc *Service, runID string) []agentdto.AgentRunEvent {
	t.Helper()
	var out []agentdto.AgentRunEvent
	after := int64(0)
	for {
		batch, err := svc.store.ListEventsAfter(context.Background(), runID, after, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if len(batch) == 0 {
			return out
		}
		out = append(out, batch...)
		after = batch[len(batch)-1].Sequence
		if len(batch) < 1000 {
			return out
		}
	}
}

// TestStreamingFramesDoNotChangeContextUsage 固定最终输入，仅将流式帧数从 10 增至 1000：
// 全部流式帧走纯内存 EventBroker 直推（0 条 message_delta 落 PG，仅落 message_start/message_end 检查点），
// 且模型输入初估的计数遍历、统计事件数与最终快照必须完全一致，不得产生逐帧统计开销。
func TestStreamingFramesDoNotChangeContextUsage(t *testing.T) {
	runCase := func(frames int) (calls, chars, usageEvents, persistedDeltaEvents, ephemeralDeltas int, payloads []agentdto.ContextUsagePayload) {
		ports, modelStep, _, _, _, _ := newTestPorts()
		counter := &countingTokenCounter{}
		ports.Execution.TokenCounter = counter
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)

		deltaCh, unsub := svc.Broker().SubscribeDelta(testRunID)
		defer unsub()
		modelStep.execute = func(input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
			for index := 1; index <= frames; index++ {
				if onDelta != nil {
					onDelta("text", "字")
				}
				// 模拟在线消费端实时读取临时流，防止 64 帧有界缓冲丢帧。
				for len(deltaCh) > 0 {
					<-deltaCh
					ephemeralDeltas++
				}
			}
			return agentdto.ModelStepResult{
				Text: "固定最终回答", TaskID: "task-stream-usage",
				ContextWindow: 128000, MaxOutputTokens: 16384, Wire: "chat_completions",
			}, nil
		}
		resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
			ProtocolVersion: 1, RunID: testRunID, SystemPrompt: "系统规则",
			Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"请分析画布内容"}`)},
		})
		if err != nil || resp.ErrorCode != "" {
			t.Fatalf("HandleModel 失败: %+v err=%v", resp, err)
		}
		for len(deltaCh) > 0 {
			<-deltaCh
			ephemeralDeltas++
		}
		calls, chars = counter.snapshot()
		for _, event := range allEventsForRun(t, svc, testRunID) {
			switch event.Kind {
			case agentdto.EventContextUsage:
				usageEvents++
				var payload agentdto.ContextUsagePayload
				if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
					t.Fatalf("统计事件损坏: %v", err)
				}
				payloads = append(payloads, payload)
			case agentdto.EventMessageDelta, agentdto.EventReasoningDelta:
				persistedDeltaEvents++
			}
		}
		return calls, chars, usageEvents, persistedDeltaEvents, ephemeralDeltas, payloads
	}

	calls10, chars10, usages10, persisted10, deltas10, payloads10 := runCase(10)
	calls1000, chars1000, usages1000, persisted1000, deltas1000, payloads1000 := runCase(1000)
	if persisted10 != 0 || persisted1000 != 0 {
		t.Fatalf("热路径流式增量不得落 PG 事件表: 10→%d, 1000→%d", persisted10, persisted1000)
	}
	if deltas10 != 10 || deltas1000 != 1000 {
		t.Fatalf("内存直推临时流式事件数异常: 10→%d, 1000→%d", deltas10, deltas1000)
	}
	if calls10 != calls1000 || chars10 != chars1000 {
		t.Fatalf("统计遍历随流式帧数变化: calls=%d/%d chars=%d/%d", calls10, calls1000, chars10, chars1000)
	}
	if usages10 != 2 || usages1000 != 2 {
		t.Fatalf("用量事件数应固定为初估+补充预算: 10→%d, 1000→%d", usages10, usages1000)
	}
	if len(payloads10) != len(payloads1000) {
		t.Fatalf("用量快照数量不同: %d vs %d", len(payloads10), len(payloads1000))
	}
	for index := range payloads10 {
		left, _ := json.Marshal(payloads10[index])
		right, _ := json.Marshal(payloads1000[index])
		if string(left) != string(right) {
			t.Fatalf("用量快照 %d 随帧数变化: %s vs %s", index, left, right)
		}
	}
}

// testPNGDataURL 生成固定尺寸的有效 PNG Data URL，用于校验图片元数据计数而非 Base64 长度。
func testPNGDataURL(t testing.TB, width, height int) string {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buffer.Bytes())
}

// longSessionMultiImageFixture 构造固定长会话 + 多图输入：60 条历史文本、10 批各 4 张图片（共 40 张）、
// 3 个工具定义与固定系统片段；返回期望的文本计次与图片 Token 数用于确定性断言。
func longSessionMultiImageFixture(t testing.TB) (sections []promptSection, messages []map[string]any, tools []map[string]any, responseFormat map[string]any, expectedCalls, expectedImages int) {
	t.Helper()
	dataURL := testPNGDataURL(t, 16, 16)
	sections = []promptSection{
		{Category: agentservice.ContextCategorySystemPrompt, Text: "系统规则：" + strings.Repeat("保持精确。", 20)},
		{Category: agentservice.ContextCategorySkills, Text: "技能说明：" + strings.Repeat("使用原生工具。", 20)},
	}
	for i := 0; i < 60; i++ {
		messages = append(messages, map[string]any{
			"role":    "user",
			"content": fmt.Sprintf("长会话第 %d 轮：%s", i, strings.Repeat("历史内容", 30)),
		})
	}
	for batch := 0; batch < 10; batch++ {
		parts := []any{map[string]any{"type": "text", "text": fmt.Sprintf("多图批次 %d 的说明", batch)}}
		for imageIndex := 0; imageIndex < 4; imageIndex++ {
			parts = append(parts, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": dataURL},
			})
		}
		messages = append(messages, map[string]any{"role": "user", "content": parts})
	}
	for i := 0; i < 3; i++ {
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        fmt.Sprintf("tool_%d", i),
				"description": "读取画布节点与素材元数据",
				"parameters":  map[string]any{"type": "object"},
			},
		})
	}
	responseFormat = map[string]any{"type": "json_object"}
	// 2 个系统片段 + 70 条消息文本 + 1 个工具定义片段 + 1 个 other（toolChoice+responseFormat）。
	expectedCalls = 2 + len(messages) + 1 + 1
	expectedImages = 40
	return sections, messages, tools, responseFormat, expectedCalls, expectedImages
}

// TestLongSessionMultiImageUsageCounts 固定长会话与 40 张图片输入，验证文本计数次数只与互斥片段数量一致，
// 图片 Token 只按宽高离散分块估算（16×16 每张 255），不随图片字节长度或流式帧数放大。
func TestLongSessionMultiImageUsageCounts(t *testing.T) {
	sections, messages, tools, responseFormat, expectedCalls, expectedImages := longSessionMultiImageFixture(t)
	counter := &countingTokenCounter{}
	estimate := prompting.EstimateModelInputUsage(sections, messages, nil, tools, "auto", responseFormat, counter)
	calls, _ := counter.snapshot()
	if calls != expectedCalls {
		t.Fatalf("token counter calls = %d, want %d", calls, expectedCalls)
	}
	if !estimate.Available {
		t.Fatal("long session multi-image estimate must be available")
	}
	perImage, ok := agentservice.EstimateImageTokens(16, 16)
	if !ok || perImage != 255 {
		t.Fatalf("EstimateImageTokens(16,16) = %d, %v", perImage, ok)
	}
	wantCanvasTokens := int64(expectedImages) * perImage
	gotCanvasTokens := int64(0)
	for _, entry := range estimate.Breakdown {
		if entry.Key == agentservice.ContextCategoryCanvasContext {
			gotCanvasTokens = entry.Tokens
		}
	}
	if gotCanvasTokens != wantCanvasTokens {
		t.Fatalf("canvas context tokens from %d images = %d, want %d", expectedImages, gotCanvasTokens, wantCanvasTokens)
	}
}

// BenchmarkEstimateModelInputUsageLongSessionMultiImage 记录长会话 + 多图输入的最终输入估算基线
// （固定 70 条消息/40 张图片/固定工具定义），重复运行观察内存分配稳定性。
func BenchmarkEstimateModelInputUsageLongSessionMultiImage(b *testing.B) {
	sections, messages, tools, responseFormat, expectedCalls, expectedImages := longSessionMultiImageFixture(b)
	b.ReportAllocs()
	b.ReportMetric(float64(len(messages)), "messages")
	b.ReportMetric(float64(expectedImages), "images")
	b.ReportMetric(float64(expectedCalls), "text-sections")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		estimate := prompting.EstimateModelInputUsage(sections, messages, nil, tools, "auto", responseFormat, agentservice.HeuristicTokenCounter{})
		if !estimate.Available || len(estimate.Breakdown) == 0 {
			b.Fatal("estimate unavailable")
		}
	}
}

// BenchmarkEstimateContextUsageLargeInput 记录大上下文下七类计数校准、分配与事件载荷大小基线。
func BenchmarkEstimateContextUsageLargeInput(b *testing.B) {
	sections := make([]agentservice.ContextSection, 0, 256)
	for index := 0; index < 128; index++ {
		sections = append(sections, agentservice.ContextSection{
			Category: agentservice.ContextCategoryConversation,
			Text:     fmt.Sprintf("%d 用户消息：请分析画布节点与素材。assistant reply with additional context details.", index) + strings.Repeat("内容", 80),
		})
	}
	sections = append(sections,
		agentservice.ContextSection{Category: agentservice.ContextCategorySystemPrompt, Text: strings.Repeat("系统规则与执行配置。", 200)},
		agentservice.ContextSection{Category: agentservice.ContextCategorySkills, Text: strings.Repeat("技能说明 skill instructions。", 120)},
		agentservice.ContextSection{Category: agentservice.ContextCategoryTools, Text: strings.Repeat(`{"name":"get_canvas_summary","description":"读取画布"}`, 80)},
		agentservice.ContextSection{Category: agentservice.ContextCategoryCanvasContext, Text: strings.Repeat(`{"id":"n1","content":"画布引用正文"}`, 100)},
		agentservice.ContextSection{Category: agentservice.ContextCategoryMemory, Text: strings.Repeat("长期偏好：保持简洁。", 40)},
	)
	counter := agentservice.HeuristicTokenCounter{}
	estimate := agentservice.EstimateContextUsage(sections, counter)
	calibrated, err := agentservice.CalibrateContextBreakdown(estimate.Breakdown, estimate.Tokens+17)
	if err != nil {
		b.Fatal(err)
	}
	payload := agentservice.NewModelInputAvailable(1, 1, agentdto.ContextUsageSourceProviderInput, estimate.Tokens+17, calibrated, 128000, 16384, 106496)
	encoded, _ := json.Marshal(payload)
	eventSize := len(encoded)
	b.ReportAllocs()
	for index := 0; index < b.N; index++ {
		result := agentservice.EstimateContextUsage(sections, counter)
		if _, err := agentservice.CalibrateContextBreakdown(result.Breakdown, result.Tokens+17); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(eventSize), "event-bytes")
}
