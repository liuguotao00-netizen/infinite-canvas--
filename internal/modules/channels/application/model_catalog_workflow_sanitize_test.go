package application

import (
	"encoding/json"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/testutil/testdb"
)

func TestSanitizePublicChannelModelStripsWorkflowJSONAndKeepsEnabledFields(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{})

	rawConfig := `{
		"version": 1,
		"workflow": {
			"kind": "workflow",
			"fields": [
				{"nodeId": "10", "fieldName": "text", "label": "提示词", "required": true},
				{"nodeId": "11", "fieldName": "steps", "label": "步数", "enabled": true, "default": 20},
				{"nodeId": "12", "fieldName": "secret_seed", "label": "隐藏内部参数", "enabled": false}
			],
			"workflowJson": {
				"10": {"class_type": "CLIPTextEncode", "inputs": {"text": "secret prompt graph"}}
			},
			"workflowGraph": {
				"nodes": [{"id": 10, "type": "CLIPTextEncode"}]
			}
		}
	}`

	cm := &channelsdto.ChannelModel{
		ID:                   "cm-wf-1",
		ChannelID:            "ch-comfy",
		ModelKey:             "comfy-wf-demo",
		DisplayName:          "Comfy 演示工作流",
		Capability:           "image",
		Protocol:             string(channelsdto.ChannelInterfaceComfyUIImage),
		BillingMode:          "per_call",
		PriceCurrency:        "credits",
		CapabilityConfigJSON: rawConfig,
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{
				ID:                    "tier-1",
				Enabled:               true,
				PriceConfigured:       true,
				BillingMode:           "per_call",
				UnitPriceMicrocredits: 1_000_000,
			},
		},
	}

	item, err := svc.sanitizePublicChannelModel("", cm)
	if err != nil {
		t.Fatalf("sanitizePublicChannelModel failed: %v", err)
	}
	if !item.Available {
		t.Fatalf("expected workflow model available")
	}
	if item.ParsedCapability == nil || item.ParsedCapability.Workflow == nil {
		t.Fatalf("expected ParsedCapability.Workflow present")
	}
	if item.ParsedCapability.Workflow.WorkflowJSON != nil {
		t.Fatalf("expected ParsedCapability.Workflow.WorkflowJSON nil, got %#v", item.ParsedCapability.Workflow.WorkflowJSON)
	}
	if item.ParsedCapability.Workflow.WorkflowGraph != nil {
		t.Fatalf("expected ParsedCapability.Workflow.WorkflowGraph nil, got %#v", item.ParsedCapability.Workflow.WorkflowGraph)
	}
	if item.ParsedCapability.Workflow.Kind != "workflow" {
		t.Fatalf("expected kind=workflow, got %q", item.ParsedCapability.Workflow.Kind)
	}
	if len(item.ParsedCapability.Workflow.Fields) != 2 {
		t.Fatalf("expected 2 enabled fields, got %d (%+v)", len(item.ParsedCapability.Workflow.Fields), item.ParsedCapability.Workflow.Fields)
	}

	// 验证序列化后的前台响应 JSON 中绝不含 workflowJson / workflowGraph，且保留 kind 与 enabled != false 的 fields。
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("marshal PublicChannelModel failed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("unmarshal PublicChannelModel failed: %v", err)
	}
	capCfg, ok := payload["capabilityConfig"].(map[string]any)
	if !ok {
		t.Fatalf("missing capabilityConfig in JSON: %s", string(encoded))
	}
	wf, ok := capCfg["workflow"].(map[string]any)
	if !ok {
		t.Fatalf("missing workflow in capabilityConfig: %s", string(encoded))
	}
	if _, exists := wf["workflowJson"]; exists {
		t.Fatalf("public model catalog must NOT leak workflowJson: %s", string(encoded))
	}
	if _, exists := wf["workflowGraph"]; exists {
		t.Fatalf("public model catalog must NOT leak workflowGraph: %s", string(encoded))
	}
	if wf["kind"] != "workflow" {
		t.Fatalf("expected workflow.kind=workflow, got %v", wf["kind"])
	}
	fields, ok := wf["fields"].([]any)
	if !ok || len(fields) != 2 {
		t.Fatalf("expected 2 enabled fields in JSON, got %#v", wf["fields"])
	}
	for _, rawField := range fields {
		f, _ := rawField.(map[string]any)
		if f["fieldName"] == "secret_seed" {
			t.Fatalf("disabled field secret_seed must be stripped from public model catalog")
		}
	}
}
