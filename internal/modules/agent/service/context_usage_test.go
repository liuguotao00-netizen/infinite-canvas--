package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestContextUsageContractFixturesAndStrictDecode(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "testdata", "agent-context-usage", "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payloads []json.RawMessage
	if err := json.Unmarshal(raw, &payloads); err != nil {
		t.Fatal(err)
	}
	if len(payloads) != 4 {
		t.Fatalf("契约样本数=%d", len(payloads))
	}
	for index, item := range payloads {
		payload, err := DecodeStrictContextUsagePayload(item)
		if err != nil {
			t.Fatalf("样本 %d 解码失败: %v", index, err)
		}
		if err := ValidateContextUsagePayload(payload); err != nil {
			t.Fatalf("样本 %d 校验失败: %v", index, err)
		}
		// DTO 序列化后再次严格解码必须保持同一合法形状。
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeStrictContextUsagePayload(encoded); err != nil {
			t.Fatalf("样本 %d 往返失败: %v", index, err)
		}
	}
	invalid := []string{
		`{"schemaVersion":2,"scope":"session","state":"available","source":"pi_estimate","tokens":1}`,
		`{"schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":1.5}`,
		`{"schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":-1}`,
		`{"schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":1,"step":1}`,
		`{"schemaVersion":1,"scope":"session","state":"available","source":"provider_input","tokens":1}`,
		`{"schemaVersion":1,"scope":"model_input","state":"available","source":"pi_estimate","step":1,"attempt":1,"tokens":1}`,
		`{"schemaVersion":1,"scope":"model_input","state":"available","source":"provider_input","step":0,"attempt":1,"tokens":1}`,
		`{"schemaVersion":1,"scope":"model_input","state":"available","source":"provider_input","step":1,"attempt":1,"tokens":1,"contextWindow":0}`,
		`{"schemaVersion":1,"scope":"model_input","state":"available","source":"provider_input","step":1,"attempt":1,"tokens":2,"breakdown":[{"key":"tools","tokens":1}]}`,
		`{"schemaVersion":1,"scope":"model_input","state":"available","source":"provider_input","step":1,"attempt":1,"tokens":2,"breakdown":[{"key":"tools","tokens":1},{"key":"tools","tokens":1}]}`,
		`{"schemaVersion":1,"scope":"model_input","state":"invalidated","step":1,"attempt":1,"reason":"cancelled","tokens":10}`,
		`{"schemaVersion":1,"scope":"session","state":"invalidated","reason":"retry"}`,
		`{"schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":1,"unknown":1}`,
		`{"schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":99999999999999999999}`,
	}
	for _, item := range invalid {
		if _, err := DecodeStrictContextUsagePayload([]byte(item)); err == nil {
			t.Fatalf("应拒绝非法载荷: %s", item)
		}
	}
}

func TestHeuristicCounterCalibrationAndBudgetRules(t *testing.T) {
	counter := HeuristicTokenCounter{}
	count := counter.CountText("中文ab")
	if !count.Available || count.Tokens != 2*0.75+2*0.25 {
		t.Fatalf("启发式计数错误: %+v", count)
	}
	estimate := EstimateContextUsage([]ContextSection{
		{Category: ContextCategorySystemPrompt, Text: "中文"},
		{Category: ContextCategoryConversation, Text: "abc"},
	}, counter)
	if !estimate.Available || estimate.Tokens <= 0 || estimate.Breakdown == nil {
		t.Fatalf("分类初估错误: %+v", estimate)
	}

	under, err := CalibrateContextBreakdown([]agentdto.ContextBreakdownEntry{
		{Key: ContextCategorySkills, Tokens: 300},
		{Key: ContextCategoryTools, Tokens: 200},
		{Key: ContextCategoryConversation, Tokens: 400},
	}, 1000)
	if err != nil || !sameBreakdown(under, []agentdto.ContextBreakdownEntry{
		{Key: ContextCategorySkills, Tokens: 300},
		{Key: ContextCategoryTools, Tokens: 200},
		{Key: ContextCategoryConversation, Tokens: 400},
		{Key: ContextCategoryOther, Tokens: 100},
	}) {
		t.Fatalf("不足校准错误: %+v err=%v", under, err)
	}
	over, err := CalibrateContextBreakdown([]agentdto.ContextBreakdownEntry{
		{Key: ContextCategorySkills, Tokens: 300},
		{Key: ContextCategoryTools, Tokens: 200},
		{Key: ContextCategoryConversation, Tokens: 400},
	}, 600)
	if err != nil || !sameBreakdown(over, []agentdto.ContextBreakdownEntry{
		{Key: ContextCategorySkills, Tokens: 200},
		{Key: ContextCategoryTools, Tokens: 133},
		{Key: ContextCategoryConversation, Tokens: 267},
	}) {
		t.Fatalf("缩小校准错误: %+v err=%v", over, err)
	}
	// 平局按七类固定顺序分配余数。
	tie, err := CalibrateContextBreakdown([]agentdto.ContextBreakdownEntry{
		{Key: ContextCategoryTools, Tokens: 1},
		{Key: ContextCategorySkills, Tokens: 1},
	}, 1)
	if err != nil || len(tie) != 1 || tie[0].Key != ContextCategorySkills {
		t.Fatalf("平局顺序错误: %+v err=%v", tie, err)
	}
	budget, ok := ComputeContextInputBudget(128000, 16384)
	if !ok || budget != 106496 {
		t.Fatalf("输入预算公式错误: budget=%d ok=%v", budget, ok)
	}
	if _, ok := ComputeContextInputBudget(128000, 0); ok {
		t.Fatal("缺少输出限制时不得给出预算")
	}
	if _, ok := ComputeContextInputBudget(1000, 1200); ok {
		t.Fatal("预算非正时应省略")
	}
	if tokens, ok := EstimateImageTokens(512, 512); !ok || tokens != 255 {
		t.Fatalf("图片估算错误: %d %v", tokens, ok)
	}
	mediaEstimate := EstimateContextUsage([]ContextSection{{Category: ContextCategoryConversation, Media: []ContextMediaPart{{Kind: "image"}}}}, counter)
	if mediaEstimate.Available {
		t.Fatal("缺少媒体元数据时不得给出可信明细")
	}
}

type testCounter struct {
	calls int
}

func (c *testCounter) CountText(text string) TokenCount {
	c.calls++
	return TokenCount{Tokens: float64(len([]rune(text))), Method: "test", Available: true}
}

func TestTokenCountCacheReusesImmutableSegmentsPerModel(t *testing.T) {
	base := &testCounter{}
	cache := NewTokenCountCache(8)
	firstModel := cache.Wrap(base, "model-a")
	secondModel := cache.Wrap(base, "model-b")
	if got := firstModel.CountText("中文片段"); got.Tokens != 4 || !got.Available {
		t.Fatalf("首次计数错误: %+v", got)
	}
	firstModel.CountText("中文片段")
	firstModel.CountText("中文片段")
	if base.calls != 1 {
		t.Fatalf("同一模型/内容应复用缓存，calls=%d", base.calls)
	}
	secondModel.CountText("中文片段")
	if base.calls != 2 {
		t.Fatalf("不同模型编码不得复用计数，calls=%d", base.calls)
	}
}

func sameBreakdown(left, right []agentdto.ContextBreakdownEntry) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
