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
			Preset:          "ecommerce_main",
			PinnedSourceIDs: []string{"ks-user-vi", "ks-non-existent"},
		},
	)
	if !state.Available {
		t.Fatalf("expected knowledge available via mounted user sources")
	}
	if state.AutoSystem {
		t.Fatalf("expected autoSystem disabled when explicitly false")
	}
	if state.Preset != "ecommerce_main" {
		t.Fatalf("unexpected preset: %s", state.Preset)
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
}
