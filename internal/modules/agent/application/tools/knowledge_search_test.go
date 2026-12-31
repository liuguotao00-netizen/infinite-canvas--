package tools

import (
	"context"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

type fakeKnowledgePort struct {
	lastReq agentdto.KnowledgeSearchRequest
	result  agentdto.KnowledgeSearchResult
}

func (f *fakeKnowledgePort) HasActiveSystemKnowledge(context.Context) (bool, error) {
	return true, nil
}

func (f *fakeKnowledgePort) ListUserKnowledgeSources(context.Context, string) ([]agentdto.KnowledgeSourceSummary, error) {
	return nil, nil
}

func (f *fakeKnowledgePort) SearchKnowledge(_ context.Context, req agentdto.KnowledgeSearchRequest) (agentdto.KnowledgeSearchResult, error) {
	f.lastReq = req
	return f.result, nil
}

func TestKnowledgeSearchToolForwardsRunConfigAndReturnsEvidence(t *testing.T) {
	fake := &fakeKnowledgePort{
		result: agentdto.KnowledgeSearchResult{
			Hits: []agentdto.KnowledgeSearchHit{
				{ID: "kb-1", Title: "淘宝主图规范", Guidance: "首图建议 1:1，留出顶部安全区。", DomainLabel: "平台规则"},
			},
			Evidence: []agentdto.KnowledgeEvidenceItem{
				{ID: "kb-1", Title: "淘宝主图规范", Scope: "system", DomainLabel: "平台规则", Summary: "首图建议 1:1"},
			},
			Total: 1,
		},
	}
	reg := NewRegistry(nil, nil, nil, nil, nil, nil, nil).WithKnowledge(fake)
	ec := &ExecContext{
		Ctx:                   context.Background(),
		UserID:                "u-1",
		KnowledgeAutoSystem:   true,
		KnowledgePresets:      []string{"ecommerce_main", "ecommerce_detail"},
		KnowledgePinnedIDs:    []string{"ks-vi"},
		KnowledgeMentionedIDs: []string{"ks-sku"},
	}
	res, terminate, err := reg.Execute(ec, "knowledge_search", map[string]any{
		"query":    "淘宝 耳机 主图",
		"platform": "taobao",
		"limit":    float64(5),
	})
	if err != nil || terminate {
		t.Fatalf("unexpected err=%v terminate=%v", err, terminate)
	}
	if ok, _ := res["ok"].(bool); !ok {
		t.Fatalf("expected ok=true, got %+v", res)
	}
	if fake.lastReq.UserID != "u-1" || len(fake.lastReq.Presets) != 2 || fake.lastReq.Presets[0] != "ecommerce_main" || fake.lastReq.Presets[1] != "ecommerce_detail" || fake.lastReq.Platform != "taobao" || fake.lastReq.Limit != 5 {
		t.Fatalf("unexpected forwarded req: %+v", fake.lastReq)
	}
	if len(fake.lastReq.PinnedSourceIDs) != 1 || len(fake.lastReq.MentionedSourceIDs) != 1 {
		t.Fatalf("expected pinned and mentioned source IDs forwarded: %+v", fake.lastReq)
	}
}
