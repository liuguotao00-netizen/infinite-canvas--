package service

import "testing"

func TestParseTokenUsageFromGeminiResponseIncludesThoughtsTokenCount(t *testing.T) {
	// 非流式整包：candidatesTokenCount + thoughtsTokenCount 累加为 OutputTokens。
	body := []byte(`{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":120,"candidatesTokenCount":35,"thoughtsTokenCount":165,"cachedContentTokenCount":20,"totalTokenCount":320}}`)
	got := ParseTokenUsageFromResponse(body, "text")
	if !got.Available || got.InputTokens != 120 || got.OutputTokens != 200 || got.CachedTokens != 20 {
		t.Fatalf("gemini non-stream usage = %+v, want input=120 output=200 cached=20", got)
	}

	// 流式 SSE：最终帧 usageMetadata 同样累加 thoughtsTokenCount。
	sse := []byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"think\",\"thought\":true}]}}],\"usageMetadata\":{\"promptTokenCount\":90,\"thoughtsTokenCount\":40}}\n\n" +
		"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"done\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":90,\"candidatesTokenCount\":15,\"thoughtsTokenCount\":85}}\n\n")
	gotSSE := ParseTokenUsageFromResponse(sse, "text")
	if !gotSSE.Available || gotSSE.InputTokens != 90 || gotSSE.OutputTokens != 100 {
		t.Fatalf("gemini sse usage = %+v, want input=90 output=100", gotSSE)
	}

	// 仅包含 thoughtsTokenCount（无 candidatesTokenCount）时同样必须计费。
	thoughtsOnly := ParseTokenUsageFromResponse([]byte(`{"usageMetadata":{"promptTokenCount":40,"thoughtsTokenCount":60}}`), "text")
	if !thoughtsOnly.Available || thoughtsOnly.InputTokens != 40 || thoughtsOnly.OutputTokens != 60 {
		t.Fatalf("gemini thoughts-only usage = %+v, want input=40 output=60", thoughtsOnly)
	}
}
