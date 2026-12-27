package tools

import (
	"reflect"
	"testing"
)

func TestMediaMaterializationFactPartialOutputsAndMissingFields(t *testing.T) {
	partial := map[string]any{"media": []any{
		map[string]any{"dataUrl": "/api/resources/a/file", "storageKey": "sk-a"},
		map[string]any{"mimeType": "image/png"},
	}}
	fact := mediaMaterializationFact(partial, "")
	if fact["expected"] != 2 || fact["materialized"] != 1 {
		t.Fatalf("部分物化统计错误: %+v", fact)
	}
	if indexes, ok := fact["failedOutputIndexes"].([]int); !ok || !reflect.DeepEqual(indexes, []int{1}) {
		t.Fatalf("失败输出索引错误: %+v", fact)
	}
	full := map[string]any{"outputs": []any{
		map[string]any{"assetId": "asset-1"},
		map[string]any{"content": "/api/resources/b/file"},
	}}
	fullFact := mediaMaterializationFact(full, "")
	if fullFact["expected"] != 2 || fullFact["materialized"] != 2 || fullFact["failedOutputIndexes"] != nil {
		t.Fatalf("完整物化统计错误: %+v", fullFact)
	}
	if mediaMaterializationFact(map[string]any{"other": true}, "纯文本输出") == nil {
		t.Fatal("仅文本输出也应记录单输出物化事实")
	}
	if mediaMaterializationFact(map[string]any{}, "") != nil {
		t.Fatal("空输出不应伪造物化事实")
	}
}
