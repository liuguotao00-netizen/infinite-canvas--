package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type nodeReferenceCase struct {
	Name     string                     `json:"name"`
	Node     map[string]any             `json:"node"`
	Expected map[string][]string        `json:"expected"`
	Contains *nodeReferenceContainsCase `json:"contains,omitempty"`
}

type nodeReferenceContainsCase struct {
	Target     string `json:"target"`
	All        bool   `json:"all"`
	Delete     bool   `json:"delete"`
	Dependency bool   `json:"dependency"`
}

func loadNodeReferenceCases(t *testing.T) []nodeReferenceCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "node_reference_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Cases []nodeReferenceCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	cases := payload.Cases
	if len(cases) == 0 {
		t.Fatal("缺少节点引用契约样例")
	}
	return cases
}

// TestNodeReferenceContractCases 验证 Go 侧引用提取与样例一致，前端测试读取同一样例对账。
func TestNodeReferenceContractCases(t *testing.T) {
	intents := map[string]NodeReferencePurpose{
		"all":        NodeReferencePurposeAll,
		"delete":     NodeReferencePurposeDelete,
		"dependency": NodeReferencePurposeDependency,
	}
	for _, item := range loadNodeReferenceCases(t) {
		for key, purpose := range intents {
			want := item.Expected[key]
			if want == nil {
				want = []string{}
			}
			got := NodeReferenceIDs(item.Node, purpose)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s(%s): NodeReferenceIDs=%v，期望 %v", item.Name, key, got, want)
			}
		}
		if item.Contains == nil {
			continue
		}
		for key, purpose := range intents {
			want := map[string]bool{"all": item.Contains.All, "delete": item.Contains.Delete, "dependency": item.Contains.Dependency}[key]
			if got := NodeReferencesTarget(item.Node, item.Contains.Target, purpose); got != want {
				t.Errorf("%s(%s): NodeReferencesTarget(%q)=%v，期望 %v", item.Name, key, item.Contains.Target, got, want)
			}
		}
	}
}

// TestNodeReferenceFieldsAreComplete 保证字段清单可被两端解析且用途标记明确。
func TestNodeReferenceFieldsAreComplete(t *testing.T) {
	shapes := map[string]bool{
		NodeReferenceShapeValue: true, NodeReferenceShapeList: true, NodeReferenceShapeRecords: true,
		NodeReferenceShapeMentions: true, NodeReferenceShapeJSONContains: true,
	}
	for _, field := range NodeReferenceFields() {
		if field.Path == "" || len(field.Path) < len("metadata.") || field.Path[:len("metadata.")] != "metadata." {
			t.Errorf("引用字段路径无效：%q", field.Path)
		}
		if !shapes[field.Shape] {
			t.Errorf("%s: 未知引用形态 %q", field.Path, field.Shape)
		}
		if field.Shape == NodeReferenceShapeRecords && len(field.Keys) == 0 {
			t.Errorf("%s: records 必须声明 Keys", field.Path)
		}
		provenance := field.Path == "metadata.copiedFromNodeId"
		if !field.BlocksDelete && !field.DependsOn && !provenance {
			t.Errorf("%s: 引用字段必须参与删除保护或依赖分析（仅溯源字段可例外）", field.Path)
		}
		if field.Shape == NodeReferenceShapeMentions && !field.DependsOn {
			t.Errorf("%s: 提示词引用必须参与依赖分析", field.Path)
		}
	}
}

// TestNodeReferenceSlotFieldsCompatibleWithNodeIDs 验证新增结构化槽位字段
// firstFrameSlotId / lastFrameSlotId / referenceAudioSlot 与节点 ID 引用字段共存时，
// 节点删除保护与依赖提取以 *NodeId 为准且完全兼容、互不干扰。
func TestNodeReferenceSlotFieldsCompatibleWithNodeIDs(t *testing.T) {
	node := map[string]any{
		"id":   "video-1",
		"type": "video",
		"metadata": map[string]any{
			"firstFrameNodeId":     "char-node-1",
			"firstFrameSlotId":     "outfit-office",
			"lastFrameNodeId":      "prod-node-2",
			"lastFrameSlotId":      "img-front",
			"referenceAudioNodeId": "char-node-3",
			"referenceAudioSlot":   "voice-sample",
		},
	}
	want := []string{"char-node-1", "prod-node-2", "char-node-3"}
	for _, purpose := range []NodeReferencePurpose{
		NodeReferencePurposeAll,
		NodeReferencePurposeDelete,
		NodeReferencePurposeDependency,
	} {
		got := NodeReferenceIDs(node, purpose)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("purpose=%s: NodeReferenceIDs=%v, want %v", purpose, got, want)
		}
		for _, target := range want {
			if !NodeReferencesTarget(node, target, purpose) {
				t.Fatalf("purpose=%s: expected NodeReferencesTarget(%q)=true", purpose, target)
			}
		}
		// 槽位 ID 本身不是画布节点 ID，绝不误报为节点引用。
		for _, slotID := range []string{"outfit-office", "img-front", "voice-sample"} {
			if NodeReferencesTarget(node, slotID, purpose) {
				t.Fatalf("purpose=%s: slot id %q must not be misidentified as canvas node id", purpose, slotID)
			}
		}
	}
}
