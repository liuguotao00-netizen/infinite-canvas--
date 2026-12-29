package service

import (
	"reflect"
	"testing"
)

func TestNormalizeTaskInputReferencesDeduplicatesRolesAndMask(t *testing.T) {
	input := map[string]any{
		"mode": "image",
		"referenceImages": []any{
			map[string]any{"storageKey": "resource:a", "url": "/a.png?sig=1"},
			map[string]any{"storageKey": "resource:a", "url": "/a.png?sig=2"},
			map[string]any{"storageKey": "resource:b", "url": "/b.png"},
		},
		"referenceVideos": []any{
			map[string]any{"storageKey": "resource:v", "url": "/v.mp4"},
			map[string]any{"storageKey": "resource:v", "url": "/v-copy.mp4"},
		},
		"mask": map[string]any{"storageKey": "resource:mask", "url": "/mask.png"},
	}
	if err := NormalizeTaskInputReferences(input); err != nil {
		t.Fatal(err)
	}
	images := input["referenceImages"].([]any)
	videos := input["referenceVideos"].([]any)
	if len(images) != 2 || len(videos) != 1 {
		t.Fatalf("去重结果错误: images=%d videos=%d", len(images), len(videos))
	}
	if len(input["mask"].(map[string]any)) == 0 {
		t.Fatal("蒙版引用丢失")
	}
}

func TestNormalizeTaskInputReferencesFramesAndVideoMode(t *testing.T) {
	input := map[string]any{
		"mode":      "video",
		"operation": "image_to_video",
		"metadata":  map[string]any{"videoStartFrameNodeId": "n1", "videoEndFrameNodeId": "n2"},
		"referenceImages": []any{
			map[string]any{"storageKey": "resource:start", "role": "first_frame"},
			map[string]any{"storageKey": "resource:end", "role": "last_frame"},
		},
	}
	if err := NormalizeTaskInputReferences(input); err != nil {
		t.Fatal(err)
	}
	images := input["referenceImages"].([]any)
	if len(images) != 2 || images[0].(map[string]any)["role"] != "first_frame" || images[1].(map[string]any)["role"] != "last_frame" {
		t.Fatalf("首尾帧角色错误: %#v", images)
	}
	textInput := map[string]any{
		"mode":            "video",
		"operation":       "text_to_video",
		"referenceImages": []any{map[string]any{"storageKey": "resource:a"}},
	}
	if err := NormalizeTaskInputReferences(textInput); err == nil {
		t.Fatal("文生视频携带媒体引用应被拒绝")
	}
	framesWithExtra := map[string]any{
		"mode":      "video",
		"operation": "image_to_video",
		"metadata":  map[string]any{"videoStartFrameNodeId": "n1"},
		"referenceImages": []any{
			map[string]any{"storageKey": "resource:start", "role": "first_frame"},
			map[string]any{"storageKey": "resource:unexpected"},
		},
	}
	if err := NormalizeTaskInputReferences(framesWithExtra); err == nil {
		t.Fatal("首尾帧模式携带普通参考图应被拒绝")
	}
	duplicateFrame := map[string]any{
		"mode": "video",
		"referenceImages": []any{
			map[string]any{"storageKey": "resource:a", "role": "first_frame"},
			map[string]any{"storageKey": "resource:b", "role": "first_frame"},
		},
	}
	if err := NormalizeTaskInputReferences(duplicateFrame); err == nil {
		t.Fatal("重复首帧应被拒绝")
	}
	invalid := map[string]any{"referenceImages": []any{map[string]any{"storageKey": "resource:a", "role": "unknown"}}}
	if err := NormalizeTaskInputReferences(invalid); err == nil {
		t.Fatal("未知引用角色应被拒绝")
	}
	roleOrdering := map[string]any{
		"mode": "image",
		"referenceImages": []any{
			map[string]any{"storageKey": "resource:b", "role": "reference"},
			map[string]any{"storageKey": "resource:a", "role": "reference"},
		},
	}
	if err := NormalizeTaskInputReferences(roleOrdering); err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, item := range roleOrdering["referenceImages"].([]any) {
		keys = append(keys, item.(map[string]any)["storageKey"].(string))
	}
	if !reflect.DeepEqual(keys, []string{"resource:b", "resource:a"}) {
		t.Fatalf("顺序不应被改变: %v", keys)
	}
}

func TestNormalizeTaskInputReferencesDeletesEmptyMaskAndIntentIgnoresEmptyMask(t *testing.T) {
	for _, rawMask := range []any{
		map[string]any{},
		map[string]any{"url": "   ", "storageKey": "", "dataUrl": nil},
		nil,
		"   ",
	} {
		input := map[string]any{
			"mode":            "image",
			"referenceImages": []any{map[string]any{"storageKey": "resource:img-1"}},
			"mask":            rawMask,
		}
		intentBefore := ModelRequestIntentFromTaskInput(input, "canvas_image", "image_to_image")
		if intentBefore.Inputs["mask"] != 0 {
			t.Fatalf("empty mask %#v must not count in ModelRequestIntentFromTaskInput: %#v", rawMask, intentBefore.Inputs)
		}
		if err := NormalizeTaskInputReferences(input); err != nil {
			t.Fatalf("NormalizeTaskInputReferences(mask=%#v) err = %v", rawMask, err)
		}
		if _, exists := input["mask"]; exists {
			t.Fatalf("empty mask %#v must be deleted from input, got %#v", rawMask, input["mask"])
		}
	}

	// 只有空 mask、无其他引用时同样删除。
	onlyEmptyMask := map[string]any{"mode": "image", "mask": map[string]any{}}
	if err := NormalizeTaskInputReferences(onlyEmptyMask); err != nil {
		t.Fatalf("NormalizeTaskInputReferences(only empty mask) err = %v", err)
	}
	if _, exists := onlyEmptyMask["mask"]; exists {
		t.Fatalf("only empty mask must be deleted, got %#v", onlyEmptyMask["mask"])
	}

	// 合法字符串型 mask 不得被误删。
	stringMask := map[string]any{
		"mode":            "image",
		"referenceImages": []any{map[string]any{"storageKey": "resource:img-1"}},
		"mask":            "resource:mask-1",
	}
	if err := NormalizeTaskInputReferences(stringMask); err != nil {
		t.Fatalf("NormalizeTaskInputReferences(string mask) err = %v", err)
	}
	if stringMask["mask"] != "resource:mask-1" {
		t.Fatalf("valid string mask must be preserved, got %#v", stringMask["mask"])
	}
}
