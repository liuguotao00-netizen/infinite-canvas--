package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	channelsvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
)

type providerFixture struct {
	Stream      string `json:"stream"`
	JSON        string `json:"json"`
	InputTokens int64  `json:"inputTokens"`
}

func loadProviderFixtures(t *testing.T) map[string]providerFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "testdata", "agent-context-usage", "providers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]providerFixture
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	return fixtures
}

func TestStreamingAndNonStreamingProviderUsageFixtures(t *testing.T) {
	fixtures := loadProviderFixtures(t)
	wires := map[string]string{
		"chat_completions": protocol.TextWireChatCompletion,
		"responses":        protocol.TextWireResponses,
		"claude":           protocol.TextWireClaude,
		"gemini":           "gemini",
	}
	for name, fixture := range fixtures {
		wire := wires[name]
		t.Run(name, func(t *testing.T) {
			parser := NewStreamingAgentParser(wire, nil)
			parser.Consume("text/event-stream", []byte(fixture.Stream))
			parser.Flush()
			parsed, err := parser.Result()
			if err != nil {
				t.Fatalf("流式解析失败: %v", err)
			}
			usage, _ := parsed["usage"].(map[string]any)
			input, ok := NormalizeTextProviderInputTokens(wire, usage)
			if !ok || input != fixture.InputTokens {
				t.Fatalf("流式输入归一化错误: input=%d ok=%v usage=%#v", input, ok, usage)
			}
			jsonUsage := TextProviderUsageFromRaw(wire, []byte(fixture.JSON))
			jsonInput, ok := NormalizeTextProviderInputTokens(wire, jsonUsage)
			if !ok || jsonInput != fixture.InputTokens {
				t.Fatalf("非流式输入归一化错误: input=%d ok=%v usage=%#v", jsonInput, ok, jsonUsage)
			}
			if usage["prompt_tokens"] != nil && usage["input_tokens"] != nil {
				// 协议字段互斥，不允许同时伪造另一协议的输入键。
				t.Fatalf("用量键混用: %#v", usage)
			}
		})
	}
}

func TestStreamingUsageFieldMergingStrictnessAndZeroVsMissing(t *testing.T) {
	// Claude message_start 输入/缓存不能被仅含输出的 message_delta 覆盖。
	parser := NewStreamingAgentParser(protocol.TextWireClaude, nil)
	parser.Consume("text/event-stream", []byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":50,\"cache_read_input_tokens\":40}}}\n\n"))
	parser.Consume("text/event-stream", []byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":5}}\n\ndata: {\"type\":\"message_stop\"}\n\n"))
	parser.Flush()
	parsed, err := parser.Result()
	if err != nil {
		t.Fatal(err)
	}
	usage := parsed["usage"].(map[string]any)
	if input, ok := NormalizeTextProviderInputTokens(protocol.TextWireClaude, usage); !ok || input != 90 {
		t.Fatalf("Claude 输入被覆盖: %#v", usage)
	}
	if usage["output_tokens"] != float64(5) || usage["input_tokens"] != float64(50) {
		t.Fatalf("字段合并错误: %#v", usage)
	}

	// Gemini 缺失字段不补零，真实零保留。
	geminiMissing := NewStreamingAgentParser("gemini", nil)
	geminiMissing.Consume("text/event-stream", []byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\"}]},\"finishReason\":\"STOP\"}]}\n\n"))
	geminiMissing.Flush()
	missingParsed, _ := geminiMissing.Result()
	if usage, _ := missingParsed["usage"].(map[string]any); len(usage) != 0 {
		if _, ok := NormalizeTextProviderInputTokens("gemini", usage); ok {
			t.Fatalf("缺失输入不得当作实报: %#v", usage)
		}
	}
	geminiZero := NewStreamingAgentParser("gemini", nil)
	geminiZero.Consume("text/event-stream", []byte("data: {\"candidates\":[{\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":0}}\n\n"))
	geminiZero.Flush()
	zeroParsed, _ := geminiZero.Result()
	zeroUsage, _ := zeroParsed["usage"].(map[string]any)
	if input, ok := NormalizeTextProviderInputTokens("gemini", zeroUsage); !ok || input != 0 {
		t.Fatalf("真实零应被保留: %#v", zeroUsage)
	}
	if _, exists := zeroUsage["completion_tokens"]; exists {
		t.Fatalf("缺失的 completion 字段不得补零: %#v", zeroUsage)
	}

	// 小数/负数/溢出不能作为实报保留。
	invalid := NewStreamingAgentParser(protocol.TextWireChatCompletion, nil)
	invalid.Consume("text/event-stream", []byte("data: {\"choices\":[{\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":-2,\"completion_tokens\":1.5}}\n\n"))
	invalid.Flush()
	invalidParsed, _ := invalid.Result()
	if usage, _ := invalidParsed["usage"].(map[string]any); len(usage) > 0 {
		if _, ok := NormalizeTextProviderInputTokens(protocol.TextWireChatCompletion, usage); ok {
			t.Fatalf("非法数字不得作为供应商实报: %#v", usage)
		}
	}
}

func TestStreamingUsageUnaffectedByFrameCount(t *testing.T) {
	countFrames := func(frames int) (int64, int) {
		var builder strings.Builder
		for index := 0; index < frames; index++ {
			builder.WriteString(`data: {"choices":[{"delta":{"content":"字"},"finish_reason":null}]}` + "\n\n")
		}
		builder.WriteString(`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":321,"completion_tokens":12,"total_tokens":333,"prompt_tokens_details":{"cached_tokens":40}}}` + "\n\n")
		builder.WriteString("data: [DONE]\n\n")
		parser := NewStreamingAgentParser(protocol.TextWireChatCompletion, nil)
		parser.Consume("text/event-stream", []byte(builder.String()))
		parser.Flush()
		parsed, err := parser.Result()
		if err != nil {
			t.Fatalf("frame=%d 流式解析失败: %v", frames, err)
		}
		usage, _ := parsed["usage"].(map[string]any)
		input, ok := NormalizeTextProviderInputTokens(protocol.TextWireChatCompletion, usage)
		if !ok {
			t.Fatalf("frame=%d 缺少归一化输入: %#v", frames, usage)
		}
		text, _ := parsed["text"].(string)
		return input, utf8.RuneCountInString(text)
	}
	input10, text10 := countFrames(10)
	input1000, text1000 := countFrames(1000)
	if input10 != 321 || input1000 != 321 {
		t.Fatalf("输入用量随流式帧数变化: 10→%d 1000→%d", input10, input1000)
	}
	if text10 != 10 || text1000 != 1000 {
		t.Fatalf("正文拼接数量异常: 10→%d 1000→%d", text10, text1000)
	}
}

func TestExecutionFactsFromFinalRequestBody(t *testing.T) {
	input := channelsvc.Input{
		MaxOutputTokens: 4096,
		Config: channelsvc.Config{CapabilityConfig: &channelsvc.ModelCapabilityConfig{
			Text: &channelsvc.TextCapabilityConfig{ContextWindowTokens: 128000, MaxOutputTokens: 16384},
		}},
	}
	// Claude thinking 调整后的最终 max_tokens 才是实际限制。
	body := map[string]any{"max_tokens": 16384}
	facts := BuildTextExecutionFacts(protocol.TextWireClaude, input, body, map[string]any{
		"input_tokens": float64(50), "cache_creation_input_tokens": float64(10), "cache_read_input_tokens": float64(40),
	})
	if facts["contextWindow"] != 128000 || facts["maxOutputTokens"] != 16384 || facts["inputTokens"] != int64(100) || facts["wire"] != protocol.TextWireClaude {
		t.Fatalf("执行事实错误: %#v", facts)
	}
	// 最终请求体缺少显式上限时不记录 maxOutputTokens。
	noLimit := BuildTextExecutionFacts(protocol.TextWireChatCompletion, input, map[string]any{"messages": []any{}}, map[string]any{"prompt_tokens": float64(0)})
	if _, exists := noLimit["maxOutputTokens"]; exists {
		t.Fatalf("未实际发送输出限制不得记为执行事实: %#v", noLimit)
	}
	if tokens, ok := noLimit["inputTokens"].(int64); !ok || tokens != 0 {
		t.Fatalf("真实零输入必须保留: %#v", noLimit)
	}
	if _, ok := NormalizeTextProviderInputTokens(protocol.TextWireChatCompletion, map[string]any{"total_tokens": float64(100)}); ok {
		t.Fatal("不得从 total_tokens 反推输入")
	}
}

func TestGeminiThoughtsTokenCountAddedToCompletionTokens(t *testing.T) {
	// 1. 流式解析：candidatesTokenCount + thoughtsTokenCount 累加到 completion_tokens。
	parser := NewStreamingAgentParser(protocol.TextWireGemini, nil)
	parser.Consume("text/event-stream", []byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"先思考\",\"thought\":true},{\"text\":\"回答\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":120,\"candidatesTokenCount\":30,\"thoughtsTokenCount\":170,\"totalTokenCount\":320,\"cachedContentTokenCount\":20}}\n\n"))
	parser.Flush()
	parsed, err := parser.Result()
	if err != nil {
		t.Fatalf("gemini stream parse failed: %v", err)
	}
	streamUsage, _ := parsed["usage"].(map[string]any)
	if streamUsage["prompt_tokens"] != float64(120) || streamUsage["completion_tokens"] != float64(200) || streamUsage["thoughts_tokens"] != float64(170) || streamUsage["cached_tokens"] != float64(20) {
		t.Fatalf("stream gemini usage = %#v, want prompt=120 completion=200 thoughts=170 cached=20", streamUsage)
	}

	// 2. 非流式整包解析：同样计入 thoughtsTokenCount。
	raw := []byte(`{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":80,"candidatesTokenCount":25,"thoughtsTokenCount":125,"totalTokenCount":230}}`)
	rawUsage := TextProviderUsageFromRaw("gemini", raw)
	if rawUsage["prompt_tokens"] != float64(80) || rawUsage["completion_tokens"] != float64(150) || rawUsage["thoughts_tokens"] != float64(125) {
		t.Fatalf("raw gemini usage = %#v, want prompt=80 completion=150 thoughts=125", rawUsage)
	}

	// 3. 仅有 thoughtsTokenCount（无 candidatesTokenCount）时也必须计入输出 Token。
	thoughtsOnly := TextProviderUsageFromRaw("gemini", []byte(`{"usageMetadata":{"promptTokenCount":50,"thoughtsTokenCount":90}}`))
	if thoughtsOnly["completion_tokens"] != float64(90) {
		t.Fatalf("thoughts-only gemini usage = %#v, want completion=90", thoughtsOnly)
	}
}
