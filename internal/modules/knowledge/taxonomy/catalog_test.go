package taxonomy

import (
	"strings"
	"testing"
)

func TestTaxonomyLoadedAndResolvesBilingualProducts(t *testing.T) {
	meta := Metadata()
	if meta.Roots != 26 || meta.Nodes < 60000 {
		t.Fatalf("unexpected taxonomy metadata: %+v", meta)
	}

	cases := []struct {
		query          string
		wantGroup      string
		wantAncestorID string
	}{
		{"淘宝 无线降噪耳机 主图", "tech", "el-2-2-7"},
		{"智能马桶 卫浴主图", "bathroom", "ha-10-3-6"},
		{"保湿精华液 护肤详情图", "beauty", "hb-3-2"},
		{"无谷猫粮 宠物主图", "pet", "ap-2-2-1"},
		{"北欧布艺沙发 客厅场景", "home", "fr-22"},
		{"wireless headphone hero shot", "tech", "el-2-2-7"},
	}
	for _, tc := range cases {
		match := Resolve(tc.query)
		if match.Confidence == "unclassified" {
			t.Fatalf("query %q expected classified match, got unclassified", tc.query)
		}
		if match.Group != tc.wantGroup || match.MethodAncestorID != tc.wantAncestorID {
			t.Fatalf("query %q got group=%s ancestor=%s (node=%s %s), want group=%s ancestor=%s",
				tc.query, match.Group, match.MethodAncestorID, match.Node.ID, match.Node.Path, tc.wantGroup, tc.wantAncestorID)
		}
		guidance := FormatGuidance(match)
		if !strings.Contains(guidance, "场景候选") || !strings.Contains(guidance, "叙事") {
			t.Fatalf("unexpected guidance: %s", guidance)
		}
	}
}

func TestTaxonomyBrowseRootsChildrenAndSearch(t *testing.T) {
	roots, total := Browse("", "", 1, 50)
	if total != 26 || len(roots) != 26 {
		t.Fatalf("expected 26 roots, got total=%d len=%d", total, len(roots))
	}
	children, childTotal := Browse("el", "", 1, 50)
	if childTotal == 0 || len(children) == 0 {
		t.Fatalf("expected children under root el")
	}
	found, foundTotal := Browse("", "耳机", 1, 20)
	if foundTotal == 0 || len(found) == 0 {
		t.Fatalf("expected search results for 耳机")
	}
	lineage := Lineage("el-2-2-7")
	if len(lineage) < 3 || lineage[len(lineage)-1].ID != "el" {
		t.Fatalf("unexpected lineage for el-2-2-7: %+v", lineage)
	}
}
