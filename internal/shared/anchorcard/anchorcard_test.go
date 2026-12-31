package anchorcard

import (
	"strings"
	"testing"
)

func TestCharacterCardActiveImagesAndPrompts(t *testing.T) {
	node := map[string]any{
		"id":    "node-char-1",
		"type":  "character",
		"title": "林晚",
		"metadata": map[string]any{
			"sourceCardId": "ccard_001",
			"characterCard": map[string]any{
				"name":                   "林晚",
				"role":                   "女主角",
				"appearance":             "黑长直，杏眼，左颊淡痣",
				"voiceLanguage":          "普通话",
				"voiceTimbre":            "清冷克制",
				"voiceName":              "林晚原声",
				"voiceSampleResourceKey": "resource:audio-001",
				"selectedOutfitId":       "outfit-2",
				"outfits": []any{
					map[string]any{"id": "outfit-1", "label": "日常", "storageKey": "resource:img-1", "prompt": "米色风衣"},
					map[string]any{"id": "outfit-2", "label": "晚宴", "storageKey": "resource:img-2", "prompt": "酒红色丝绒礼服"},
				},
			},
		},
	}

	imgs := ActiveImages(node)
	if len(imgs) != 1 || imgs[0].StorageKey != "resource:img-2" || !imgs[0].IsPrimary {
		t.Fatalf("unexpected active images: %+v", imgs)
	}
	if PrimaryImageStorageKey(node) != "resource:img-2" {
		t.Fatalf("unexpected primary image key: %q", PrimaryImageStorageKey(node))
	}

	voice, ok := VoiceSampleFromNode(node)
	if !ok || voice.ResourceKey != "resource:audio-001" {
		t.Fatalf("unexpected voice sample: ok=%v voice=%+v", ok, voice)
	}

	card, ok := CharacterFromNode(node)
	if !ok {
		t.Fatal("expected character card")
	}
	prompt := CompileCharacterPrompt(card)
	if !strings.Contains(prompt, "【角色锚点】林晚") || !strings.Contains(prompt, "当前服装（晚宴）：酒红色丝绒礼服") {
		t.Fatalf("unexpected character prompt: %s", prompt)
	}
	voicePrompt := CompileCharacterVoicePrompt(card)
	if !strings.Contains(voicePrompt, "【角色声音：林晚】") || !strings.Contains(voicePrompt, "清冷克制") {
		t.Fatalf("unexpected voice prompt: %s", voicePrompt)
	}

	idx, ok := BuildIndexEntry(node)
	if !ok || idx.Kind != "character" || idx.ActiveImageCount != 1 || !idx.HasVoiceSample || idx.SelectedOutfit != "晚宴" {
		t.Fatalf("unexpected index entry: ok=%v idx=%+v", ok, idx)
	}
}

func TestProductCardPromptAndActiveOrder(t *testing.T) {
	node := map[string]any{
		"id":    "node-prod-1",
		"type":  "product",
		"title": "极光保温杯",
		"metadata": map[string]any{
			"sourceCardId": "pcard_001",
			"productCard": map[string]any{
				"name":           "极光保温杯",
				"visualAnchor":   "哑光磨砂冰川蓝杯身，顶部银色提环",
				"verifiedSpecs":  "316不锈钢内胆，容量 480ml",
				"sellingPoints":  []any{"6小时长效保温", "一键弹盖单手开合"},
				"activeImageIds": []any{"img-2", "img-1"},
				"images": []any{
					map[string]any{"id": "img-1", "angle": "front", "storageKey": "resource:p-front"},
					map[string]any{"id": "img-2", "angle": "cutout", "storageKey": "resource:p-cutout"},
					map[string]any{"id": "img-3", "angle": "detail", "storageKey": "resource:p-detail"},
				},
			},
		},
	}

	imgs := ActiveImages(node)
	if len(imgs) != 2 || imgs[0].StorageKey != "resource:p-cutout" || imgs[1].StorageKey != "resource:p-front" {
		t.Fatalf("expected activeImageIds order [cutout, front], got %+v", imgs)
	}

	card, ok := ProductFromNode(node)
	if !ok {
		t.Fatal("expected product card")
	}
	visualPrompt := CompileProductPrompt(card)
	if !strings.Contains(visualPrompt, "哑光磨砂冰川蓝杯身") || !strings.Contains(visualPrompt, "316不锈钢内胆") {
		t.Fatalf("visual prompt missing anchor/specs: %s", visualPrompt)
	}

	summary := BuildProductSummary(card)
	if !strings.Contains(summary, "极光保温杯") {
		t.Fatalf("unexpected product summary: %s", summary)
	}
}

func TestNormalizeInternalResourceKey(t *testing.T) {
	tests := []struct {
		name       string
		storageKey string
		rawURL     string
		want       string
	}{
		{
			name:       "已有规范resource键直接返回",
			storageKey: "resource:res-100",
			rawURL:     "/api/resources/res-200/file",
			want:       "resource:res-100",
		},
		{
			name:       "含首尾空白的resource键归一化",
			storageKey: "  resource: res-101  ",
			rawURL:     "",
			want:       "resource:res-101",
		},
		{
			name:       "空ID的resource前缀拒绝",
			storageKey: "resource:   ",
			rawURL:     "/api/resources/res-200",
			want:       "",
		},
		{
			name:       "非resource前缀的自定义storageKey不越权改写",
			storageKey: "s3:bucket/key.png",
			rawURL:     "/api/resources/res-200",
			want:       "",
		},
		{
			name:       "从站内资源详情路径提取",
			storageKey: "",
			rawURL:     "/api/resources/res_abc123",
			want:       "resource:res_abc123",
		},
		{
			name:       "从站内资源file路径提取",
			storageKey: "",
			rawURL:     "/api/resources/res_abc123/file",
			want:       "resource:res_abc123",
		},
		{
			name:       "带查询参数与片段的站内资源路径提取",
			storageKey: "",
			rawURL:     " /api/resources/res_abc123/file?token=xyz&download=1#hash ",
			want:       "resource:res_abc123",
		},
		{
			name:       "带查询参数无file后缀提取",
			storageKey: "",
			rawURL:     "/api/resources/res_abc123?v=2",
			want:       "resource:res_abc123",
		},
		{
			name:       "非file子路径拒绝提取",
			storageKey: "",
			rawURL:     "/api/resources/res_abc123/thumbnail",
			want:       "",
		},
		{
			name:       "空资源ID路径拒绝",
			storageKey: "",
			rawURL:     "/api/resources//file",
			want:       "",
		},
		{
			name:       "路径穿越拒绝",
			storageKey: "",
			rawURL:     "/api/resources/../secret",
			want:       "",
		},
		{
			name:       "外部绝对URL不视为站内资源",
			storageKey: "",
			rawURL:     "https://cdn.example.com/api/resources/res_abc123/file",
			want:       "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeInternalResourceKey(tc.storageKey, tc.rawURL); got != tc.want {
				t.Fatalf("NormalizeInternalResourceKey(%q, %q) = %q, want %q", tc.storageKey, tc.rawURL, got, tc.want)
			}
		})
	}
}
