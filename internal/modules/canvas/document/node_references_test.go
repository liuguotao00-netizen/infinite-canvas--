package document

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

type nodeReferenceFixtureCase struct {
	Name     string              `json:"name"`
	Node     map[string]any      `json:"node"`
	Expected map[string][]string `json:"expected"`
	Contains *struct {
		Target     string `json:"target"`
		Delete     bool   `json:"delete"`
		Dependency bool   `json:"dependency"`
	} `json:"contains,omitempty"`
}

// TestApplyOperationsRejectsDeletingReferencedTargetsByContract 逐类验证节点引用契约：
// 单删任一被引用节点返回字段冲突；同批删除引用者与被引用者在两种输入顺序下都成功；
// 仅溯源引用（versionOfNodeId/copiedFromNodeId）不阻止删除。
func TestApplyOperationsRejectsDeletingReferencedTargetsByContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "contract", "testdata", "node_reference_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Cases []nodeReferenceFixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	cases := payload.Cases
	if len(cases) == 0 {
		t.Fatal("缺少节点引用契约样例")
	}
	for _, item := range cases {
		t.Run(item.Name, func(t *testing.T) {
			consumer := item.Node
			consumerID := canvasString(consumer["id"])
			if consumerID == "" || consumerID == "src" {
				t.Fatalf("样例节点 ID 无效：%v", consumer["id"])
			}
			deleteTargets := item.Expected["delete"]
			blocked := len(deleteTargets) > 0
			targetID := "src"
			if blocked {
				targetID = deleteTargets[0]
			}
			if item.Contains != nil && item.Contains.Delete {
				blocked = true
				targetID = item.Contains.Target
			}
			if targetID == consumerID {
				t.Fatalf("样例引用目标不能是节点自身：%s", targetID)
			}
			target := map[string]any{"id": targetID, "type": "image", "metadata": map[string]any{"content": "a"}}
			removeTarget := Operation{Type: "remove_node", ID: targetID, Expected: JSONRawValue(target)}
			build := func() map[string]json.RawMessage {
				nodes, err := json.Marshal([]map[string]any{target, consumer})
				if err != nil {
					t.Fatal(err)
				}
				return map[string]json.RawMessage{"nodes": nodes, "connections": json.RawMessage(`[]`)}
			}
			payload := build()
			err := ApplyOperations(payload, []Operation{removeTarget})
			if blocked {
				var appErr *kernel.AppError
				if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
					t.Fatalf("单删被引用节点应返回 409 字段冲突，got %v", err)
				}
				removeConsumer := Operation{Type: "remove_node", ID: consumerID, Expected: JSONRawValue(consumer)}
				for order, ops := range map[string][]Operation{
					"source-first":   {removeTarget, removeConsumer},
					"consumer-first": {removeConsumer, removeTarget},
				} {
					batchPayload := build()
					if err := ApplyOperations(batchPayload, ops); err != nil {
						t.Fatalf("%s: 同批删除应成功：%v", order, err)
					}
					if string(batchPayload["nodes"]) != "[]" {
						t.Fatalf("%s: 同批删除后仍残留节点：%s", order, batchPayload["nodes"])
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("仅溯源引用不应阻止删除，got %v", err)
			}
		})
	}
}
