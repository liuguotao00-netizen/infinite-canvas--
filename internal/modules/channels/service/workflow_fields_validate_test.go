package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPrepareWorkflowCapabilityConfigForSaveValidation(t *testing.T) {
	validRaw := json.RawMessage(`{
		"version": 1,
		"workflow": {
			"kind": "workflow",
			"fields": [
				{"id": "10::text", "nodeId": "10", "fieldName": "text", "source": "prompt", "required": true},
				{"id": "11:steps", "nodeId": "11", "fieldName": "steps", "fieldType": "INT", "min": 1, "max": 50, "step": 1, "default": 20},
				{"nodeId": "12", "fieldName": "image", "source": "referenceImage"}
			]
		}
	}`)
	if _, err := PrepareWorkflowCapabilityConfigForSave("wf-ok", validRaw); err != nil {
		t.Fatalf("expected valid workflow capability config accepted, got: %v", err)
	}

	cases := []struct {
		name    string
		raw     string
		wantSub string
	}{
		{
			name:    "空 nodeId",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":" ","fieldName":"steps"}]}}`,
			wantSub: "nodeId::fieldName",
		},
		{
			name:    "空 fieldName",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":""}]}}`,
			wantSub: "nodeId::fieldName",
		},
		{
			name:    "nodeId 含双冒号",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10::bad","fieldName":"steps"}]}}`,
			wantSub: "nodeId::fieldName",
		},
		{
			name:    "显式 id 与 nodeId::fieldName 不一致",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"id":"99::steps","nodeId":"10","fieldName":"steps"}]}}`,
			wantSub: "不一致",
		},
		{
			name:    "重复 nodeId::fieldName",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":"steps"},{"nodeId":"10","fieldName":"steps"}]}}`,
			wantSub: "重复",
		},
		{
			name:    "非法 source",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":"x","source":"unknown_slot"}]}}`,
			wantSub: "映射来源无效",
		},
		{
			name:    "min 大于 max",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":"steps","min":50,"max":10}]}}`,
			wantSub: "不能大于最大值",
		},
		{
			name:    "step 小于等于 0",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":"steps","min":1,"max":50,"step":0}]}}`,
			wantSub: "步长必须大于 0",
		},
		{
			name:    "options.range 中 min 大于 max",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":"steps","options":[{"range":{"min":20,"max":10}}]}]}}`,
			wantSub: "不能大于最大值",
		},
		{
			name:    "options.range 中 step 负数",
			raw:     `{"version":1,"workflow":{"kind":"workflow","fields":[{"nodeId":"10","fieldName":"steps","options":[{"range":{"min":1,"max":10,"step":-1}}]}]}}`,
			wantSub: "步长必须大于 0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := PrepareWorkflowCapabilityConfigForSave("wf-bad", json.RawMessage(tc.raw))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}
