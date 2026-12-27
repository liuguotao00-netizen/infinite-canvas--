package repository

import (
	"encoding/json"
	"testing"
)

func TestClearComfyBridgeReferenceClearsOnlyTargetSystemBridge(t *testing.T) {
	raw := []byte(`{"channels":[{"id":"c1","bridgeId":"bridge-del"},{"id":"c2","bridgeId":"bridge-keep"}],"other":"ok"}`)
	updated, changed, err := ClearComfyBridgeReference(raw, "channels", "bridge-del")
	if err != nil {
		t.Fatalf("ClearComfyBridgeReference: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true")
	}
	var decoded struct {
		Channels []map[string]any `json:"channels"`
		Other    string           `json:"other"`
	}
	if err := json.Unmarshal(updated, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Other != "ok" || len(decoded.Channels) != 2 {
		t.Fatalf("unexpected decoded payload: %+v", decoded)
	}
	if _, exists := decoded.Channels[0]["bridgeId"]; exists {
		t.Fatalf("target bridgeId must be removed: %+v", decoded.Channels[0])
	}
	if decoded.Channels[1]["bridgeId"] != "bridge-keep" {
		t.Fatalf("other bridgeId must remain intact: %+v", decoded.Channels[1])
	}

	// 不匹配时幂等无变更。
	same, changed, err := ClearComfyBridgeReference(updated, "channels", "bridge-del")
	if err != nil || changed || string(same) != string(updated) {
		t.Fatalf("expected idempotent no-op: changed=%v err=%v", changed, err)
	}
}
