package deliveryreceipt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type receiptCase struct {
	Name  string `json:"name"`
	Input struct {
		SourceKind  string `json:"sourceKind"`
		TaskID      string `json:"taskId"`
		StepID      string `json:"stepId"`
		OutputIndex int    `json:"outputIndex"`
		TargetNode  string `json:"targetNodeId"`
		Intent      string `json:"intent"`
		ResourceKey string `json:"resourceKey"`
		VersionID   string `json:"versionId"`
	} `json:"input"`
	ExpectedKey string `json:"expectedKey"`
}

func TestDeliveryReceiptKeysMatchCrossEndFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "receipt_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []receiptCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("缺少跨端回执样例")
	}
	for _, item := range cases {
		input := Input{
			SourceKind: item.Input.SourceKind, TaskID: item.Input.TaskID, StepID: item.Input.StepID,
			OutputIndex: item.Input.OutputIndex, TargetNode: item.Input.TargetNode, Intent: item.Input.Intent,
			ResourceKey: item.Input.ResourceKey, VersionID: item.Input.VersionID,
		}
		if got := Key(input); got != item.ExpectedKey {
			t.Errorf("%s: key=%q want %q", item.Name, got, item.ExpectedKey)
		}
		receipt := New(input)
		if receipt.ReceiptKey != item.ExpectedKey || receipt.CreatedAt == "" {
			t.Errorf("%s: receipt=%+v", item.Name, receipt)
		}
	}
}

func TestDeliveryReceiptWriteBeforeCheck(t *testing.T) {
	receipt := New(Input{SourceKind: "task", TaskID: "task-1", TargetNode: "node-a", Intent: "replace", ResourceKey: "resource:r1?sig=new"})
	stored := map[string]any{"storageKey": "resource:r1", "content": "/api/resources/r1/file", "deliveryReceipt": map[string]any{"receiptKey": receipt.ReceiptKey}}
	if !AlreadyDelivered(stored, receipt) {
		t.Fatal("同键回执应判定已交付")
	}
	metadataOnlyResource := map[string]any{"storageKey": "resource:r1", "content": "/api/resources/r1/file"}
	if !AlreadyDelivered(metadataOnlyResource, receipt) {
		t.Fatal("回执丢失但目标持有同一资源时应判定已交付")
	}
	if AlreadyDelivered(map[string]any{"storageKey": "resource:other", "content": "/other"}, receipt) {
		t.Fatal("不同资源不能判定为已交付")
	}
	if ReceiptKeyFromMetadata(stored) != receipt.ReceiptKey {
		t.Fatal("应能读取已落盘回执键")
	}
}
