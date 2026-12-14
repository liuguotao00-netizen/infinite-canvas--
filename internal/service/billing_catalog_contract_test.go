package service

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/model"
)

func TestResolveLogicalRevisionContractUsesSubmittedSpec(t *testing.T) {
	spec := CapabilitySpec{
		Version:    1,
		Capability: "image",
		Options: map[string]OptionConstraint{
			"size": {Values: []any{"1024x1024"}},
		},
	}
	rawSpec, _ := json.Marshal(spec)
	rawDefaults, _ := json.Marshal(map[string]any{"size": "1024x1024"})
	// 无启用线路且未启用：允许直接写入合同。
	specJSON, defaultsJSON, err := resolveLogicalRevisionContract("image", false, nil, rawSpec, rawDefaults)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCapabilitySpec(specJSON)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Capability != "image" {
		t.Fatalf("capability=%s", decoded.Capability)
	}
	var defaults map[string]any
	if err := json.Unmarshal([]byte(defaultsJSON), &defaults); err != nil {
		t.Fatal(err)
	}
	if defaults["size"] != "1024x1024" {
		t.Fatalf("defaults=%v", defaults)
	}
}

func TestResolveLogicalRevisionContractRejectsEnabledWithoutRoutes(t *testing.T) {
	_, _, err := resolveLogicalRevisionContract("image", true, []model.LogicalModelRoute{}, nil, nil)
	if err == nil {
		t.Fatal("expected error")
	}
}
