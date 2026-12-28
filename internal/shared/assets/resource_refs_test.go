package assets

import (
	"reflect"
	"testing"
)

func TestExtractResourceIDsFromAnyCoversKeysEmbeddedAndSliceVariants(t *testing.T) {
	doc := map[string]any{
		"nodes": []map[string]any{
			{
				"id":   "n1",
				"type": "image",
				"metadata": map[string]any{
					"storageKey":   "resource:res-storage-1",
					"resourceId":   "res-bare-1",
					"resource_id":  "res-bare-2",
					"resourceKey":  "res-key-bare-1",
					"resource_key": "resource:res-key-scheme-1",
				},
			},
			{
				"id":   "n2",
				"type": "text",
				"metadata": map[string]any{
					"content": "第一张 ![a](/api/resources/res-md-1/file)，第二张 ![b](/api/resources/res-md-2/file?v=1) 以及 resource:res-md-3。",
					"tags":    []string{"ref /api/resources/res-slice-str/file"},
				},
			},
		},
		"extra": []any{
			map[string]any{"resourceKey": "/api/resources/res-key-url-1/file"},
			"duplicate resource:res-md-1",
		},
	}

	got := ExtractResourceIDsFromAny(doc)
	want := []string{
		"res-bare-1",
		"res-bare-2",
		"res-key-bare-1",
		"res-key-scheme-1",
		"res-key-url-1",
		"res-md-1",
		"res-md-2",
		"res-md-3",
		"res-slice-str",
		"res-storage-1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractResourceIDsFromAny = %v, want %v", got, want)
	}
	if ExtractResourceIDsFromAny(nil) != nil {
		t.Fatal("nil input must return nil")
	}
}

func TestRewriteResourceIDsInAnyPreservesMarkdownPunctuationAndChainedMappings(t *testing.T) {
	original := map[string]any{
		"nodes": []map[string]any{
			{
				"id":   "n1",
				"type": "text",
				"metadata": map[string]any{
					"content":      "看这里：![图A](/api/resources/res-a/file)，以及![图B](/api/resources/res-b/file?download=1#frag)和[链](resource:res-c)！保留未映射 /api/resources/res-keep/file。",
					"resourceKey":  "res-a",
					"resource_key": "resource:res-b",
					"resourceId":   "res-c",
					"resource_id":  "res-keep",
					"richText": map[string]any{
						"attrs": map[string]any{
							"resourceKey": "res-b",
							"src":         "/api/resources/res-a/file",
						},
					},
				},
			},
		},
	}

	// 验证单遍替换：res-a -> res-b 且 res-b -> res-b-new 不会链式二次替换。
	replacements := map[string]string{
		"res-a": "res-b",
		"res-b": "res-b-new",
		"res-c": "res-c-new",
	}
	rewritten, ok := RewriteResourceIDsInAny(original, replacements).(map[string]any)
	if !ok {
		t.Fatalf("unexpected rewritten type: %T", rewritten)
	}

	// 验证未原地篡改原入参。
	origMeta := original["nodes"].([]map[string]any)[0]["metadata"].(map[string]any)
	if origMeta["resourceKey"] != "res-a" {
		t.Fatalf("RewriteResourceIDsInAny mutated input map: %#v", origMeta)
	}

	meta := rewritten["nodes"].([]map[string]any)[0]["metadata"].(map[string]any)
	wantContent := "看这里：![图A](/api/resources/res-b/file)，以及![图B](/api/resources/res-b-new/file?download=1#frag)和[链](resource:res-c-new)！保留未映射 /api/resources/res-keep/file。"
	if meta["content"] != wantContent {
		t.Fatalf("rewritten markdown content mismatch:\n got: %q\nwant: %q", meta["content"], wantContent)
	}
	if meta["resourceKey"] != "res-b" || meta["resource_key"] != "resource:res-b-new" || meta["resourceId"] != "res-c-new" || meta["resource_id"] != "res-keep" {
		t.Fatalf("rewritten resource keys mismatch: %#v", meta)
	}
	richAttrs := meta["richText"].(map[string]any)["attrs"].(map[string]any)
	if richAttrs["resourceKey"] != "res-b-new" || richAttrs["src"] != "/api/resources/res-b/file" {
		t.Fatalf("rewritten richText attrs mismatch: %#v", richAttrs)
	}
}

func TestStripResourceRefsInTextSelectivelyStripsOnlyMatchedURLs(t *testing.T) {
	remove := map[string]struct{}{
		"res-dead-1": {},
		"res-dead-2": {},
	}
	input := "前文 ![好图](/api/resources/res-ok/file)，![坏图1](https://cdn.example.com:8443/api/resources/res-dead-1/file?v=1#top)，以及[坏2](resource:res-dead-2)和[好2](resource:res-ok-2)。"
	got, changed := StripResourceRefsInText(input, remove)
	if !changed {
		t.Fatal("expected changed=true")
	}
	want := "前文 ![好图](/api/resources/res-ok/file)，![坏图1]()，以及[坏2]()和[好2](resource:res-ok-2)。"
	if got != want {
		t.Fatalf("StripResourceRefsInText mismatch:\n got: %q\nwant: %q", got, want)
	}
	if ids := ExtractResourceIDsFromTexts(got); !reflect.DeepEqual(ids, []string{"res-ok", "res-ok-2"}) {
		t.Fatalf("remaining IDs = %v, want [res-ok res-ok-2]", ids)
	}

	// 整串即为失效 URL 时返回空字符串。
	single, singleChanged := StripResourceRefsInText("/api/resources/res-dead-1/file?download=1", remove)
	if !singleChanged || single != "" {
		t.Fatalf("single dead URL got (%q, %v), want (\"\", true)", single, singleChanged)
	}

	// 无命中时保持原样且 changed=false。
	untouched, untouchedChanged := StripResourceRefsInText("只有健康图 /api/resources/res-ok/file", remove)
	if untouchedChanged || untouched != "只有健康图 /api/resources/res-ok/file" {
		t.Fatalf("untouched got (%q, %v)", untouched, untouchedChanged)
	}
}
