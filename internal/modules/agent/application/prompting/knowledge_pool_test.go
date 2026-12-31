package prompting

import (
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestBuildFrozenKnowledgeStateExtractsMentionsAndKeepsHintsCompact(t *testing.T) {
	userSources := []agentdto.KnowledgeSourceSummary{
		{ID: "ks-user-vi", Name: "声学品牌 VI 手册", Domain: "brand", EntryCount: 12},
		{ID: "ks-user-sku", Name: "秋季耳机 SKU 参数", Domain: "product_fact", EntryCount: 28},
	}
	autoOff := false
	state := BuildFrozenKnowledgeState(
		true,
		userSources,
		"请按 @[knowledge:ks-user-sku] 给耳机做淘宝主图",
		&agentdto.KnowledgeRunConfig{
			AutoSystem:      &autoOff,
			Presets:         []string{"ecommerce_main", "auto", "ECOMMERCE_DETAIL", "ecommerce_main", "invalid_preset"},
			PinnedSourceIDs: []string{"ks-user-vi", "ks-non-existent"},
		},
	)
	if !state.Available {
		t.Fatalf("expected knowledge available via mounted user sources")
	}
	if state.AutoSystem {
		t.Fatalf("expected autoSystem disabled when explicitly false")
	}
	if len(state.Presets) != 2 || state.Presets[0] != "ecommerce_main" || state.Presets[1] != "ecommerce_detail" {
		t.Fatalf("unexpected presets: %+v", state.Presets)
	}
	if len(state.PinnedSourceIDs) != 1 || state.PinnedSourceIDs[0] != "ks-user-vi" {
		t.Fatalf("unexpected pinnedSourceIDs: %+v", state.PinnedSourceIDs)
	}
	if len(state.MentionedSourceIDs) != 1 || state.MentionedSourceIDs[0] != "ks-user-sku" {
		t.Fatalf("unexpected mentionedSourceIDs: %+v", state.MentionedSourceIDs)
	}
	if !strings.Contains(state.Hints, "声学品牌 VI 手册") || !strings.Contains(state.Hints, "秋季耳机 SKU 参数") {
		t.Fatalf("expected mounted catalog hints, got: %s", state.Hints)
	}
	if strings.Contains(state.Hints, "本轮激活系统知识场景") {
		t.Fatalf("expected no system preset hint when autoSystem is false, got: %s", state.Hints)
	}

	sysState := BuildFrozenKnowledgeState(
		true,
		nil,
		"帮我做主图和详情图",
		&agentdto.KnowledgeRunConfig{
			Presets: []string{"ecommerce_main", "ecommerce_detail"},
		},
	)
	if !sysState.Available || !sysState.AutoSystem {
		t.Fatalf("expected system knowledge available, got %+v", sysState)
	}
	if !strings.Contains(sysState.Hints, "【本轮激活系统知识场景】电商主图、详情长图") {
		t.Fatalf("expected active multi-preset hint, got: %s", sysState.Hints)
	}
}
