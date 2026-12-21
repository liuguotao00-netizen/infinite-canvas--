package service

import (
	"testing"
)

func TestParseTaskExecEnvelopeRoundTrip(t *testing.T) {
	raw, err := WithTaskExecEnvelope(map[string]any{"config": map[string]any{"model": "x"}}, TaskExecEnvelope{
		ModelKey: "x",
		Mode:     "text",
		Stream:   true,
		Custom:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	exec := ParseTaskExecEnvelope(raw)
	if exec.ModelKey != "x" || exec.Mode != "text" || !exec.Stream || !exec.Custom {
		t.Fatalf("exec=%#v", exec)
	}
	input := ParseTaskInputMap(raw)
	if _, ok := input[taskExecEnvelopeKey]; !ok {
		t.Fatal("missing _exec")
	}
	if cfg, _ := input["config"].(map[string]any); cfg["model"] != "x" {
		t.Fatalf("config=%v", input["config"])
	}
}
