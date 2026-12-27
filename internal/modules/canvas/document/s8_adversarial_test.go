package document

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPatchNodeRequiresBeforeForAllNonBookkeepingPathsAndRejectsAncestorDescendant(t *testing.T) {
	basePayload := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"id": json.RawMessage(`"c-1"`),
			"nodes": json.RawMessage(`[
				{
					"id": "n1",
					"type": "image",
					"title": "原标题",
					"metadata": {
						"prompt": "old prompt",
						"taskId": "task-1"
					}
				}
			]`),
			"connections": json.RawMessage(`[]`),
		}
	}

	// 1. 漏声明 Before 的非簿记路径必须被拒（400）。
	err := ApplyOperations(basePayload(), []Operation{{
		Type: "patch_node",
		ID:   "n1",
		Patch: map[string]json.RawMessage{
			"title":           json.RawMessage(`"新标题"`),
			"metadata.prompt": json.RawMessage(`"new prompt"`),
		},
		Before: map[string]json.RawMessage{
			"title": json.RawMessage(`"原标题"`),
		},
	}})
	if err == nil || !strings.Contains(err.Error(), "缺少基线声明") {
		t.Fatalf("missing Before declaration must be rejected, got err=%v", err)
	}

	// 2. Patch 同时修改祖先路径与子路径必须被拒（400）。
	err = ApplyOperations(basePayload(), []Operation{{
		Type: "patch_node",
		ID:   "n1",
		Patch: map[string]json.RawMessage{
			"metadata":        json.RawMessage(`{"prompt":"replaced"}`),
			"metadata.prompt": json.RawMessage(`"child"`),
		},
		Before: map[string]json.RawMessage{
			"metadata":        json.RawMessage(`{"prompt":"old prompt","taskId":"task-1"}`),
			"metadata.prompt": json.RawMessage(`"old prompt"`),
		},
	}})
	if err == nil || !strings.Contains(err.Error(), "禁止同时修改祖先路径") {
		t.Fatalf("ancestor-descendant patch must be rejected, got err=%v", err)
	}

	// 3. Before 覆盖全部非簿记 Patch 路径且额外携带断言围栏键（metadata.taskId）必须放行成功。
	payload := basePayload()
	err = ApplyOperations(payload, []Operation{{
		Type: "patch_node",
		ID:   "n1",
		Patch: map[string]json.RawMessage{
			"metadata.prompt": json.RawMessage(`"new prompt"`),
		},
		Before: map[string]json.RawMessage{
			"metadata.prompt": json.RawMessage(`"old prompt"`),
			"metadata.taskId": json.RawMessage(`"task-1"`),
		},
	}})
	if err != nil {
		t.Fatalf("valid patch with extra fence key in Before must succeed, got err=%v", err)
	}
}
