package service

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"testing"
)

func TestWriteAndReadPolicyPostgresRoundTrip(t *testing.T) {
	store := testdb.OpenTestDB(t)
	raw := json.RawMessage(`{"enabled":true,"delayMinutes":15}`)
	if err := WritePolicy(store, AutoRefund, raw, "2026-12-25T00:00:00Z"); err != nil {
		t.Fatalf("WritePolicy: %v", err)
	}
	policy, found, err := ReadPolicy(store, AutoRefund)
	if err != nil {
		t.Fatalf("ReadPolicy: %v", err)
	}
	if !found {
		t.Fatal("ReadPolicy expected found=true")
	}
	var parsed map[string]any
	if err := json.Unmarshal(policy.Value, &parsed); err != nil {
		t.Fatalf("unmarshal policy value %q: %v", string(policy.Value), err)
	}
	if parsed["enabled"] != true {
		t.Fatalf("unexpected policy value: %v", parsed)
	}
}
