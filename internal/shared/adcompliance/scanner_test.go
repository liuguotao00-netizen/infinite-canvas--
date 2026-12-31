package adcompliance

import "testing"

func TestScanTextLongestMatchAndPriority(t *testing.T) {
	violations := ScanText("最后一天！100%天然成分，全网最低价，国家级认证")
	if len(violations) != 4 {
		t.Fatalf("expected 4 deduped violations, got %d: %+v", len(violations), violations)
	}
	// high 风险优先且按词长降序：「全网最低价」(5) > 「国家级」(3)，然后 med：「100%天然」(6) > 「最后一天」(4)
	wantOrder := []string{"全网最低价", "国家级", "100%天然", "最后一天"}
	for i, want := range wantOrder {
		if violations[i].Term != want {
			t.Fatalf("index %d: want %q, got %q (all=%+v)", i, want, violations[i].Term, violations)
		}
	}
	if violations[0].Level != "high" || violations[2].Level != "med" {
		t.Fatalf("unexpected severity ordering: %+v", violations)
	}
	if violations[0].Replacement != "诚意好价" {
		t.Fatalf("unexpected replacement for 全网最低价: %q", violations[0].Replacement)
	}
}

func TestScanTextCleanCopyReturnsNil(t *testing.T) {
	if got := ScanText("甄选优质陶瓷杯，手感温润，适合日常办公饮水。"); got != nil {
		t.Fatalf("expected nil violations for compliant text, got %+v", got)
	}
}

func TestScanTextsPreservesField(t *testing.T) {
	got := ScanTexts([]TextEntry{
		{Field: "sellingPoints[0]", Text: "销量第一的保温杯"},
		{Field: "verifiedSpecs", Text: "316不锈钢内胆"},
		{Field: "visualAnchor", Text: "顶级磨砂质感"},
	})
	if len(got) != 2 {
		t.Fatalf("expected 2 field violations, got %+v", got)
	}
	if got[0].Field != "sellingPoints[0]" || got[0].Term != "销量第一" {
		t.Fatalf("unexpected first field violation: %+v", got[0])
	}
	if got[1].Field != "visualAnchor" || got[1].Term != "顶级" {
		t.Fatalf("unexpected second field violation: %+v", got[1])
	}
}
