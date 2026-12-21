package service

import "testing"

func TestTaskRequestHashIgnoresKeyOrderAndIdempotencyKey(t *testing.T) {
	left := CreateTaskRequest{
		Type: "canvas_image", Prompt: "cat", IdempotencyKey: "k1", ClientTaskID: "c1",
		Input: map[string]any{"b": 2, "a": 1, "idempotencyKey": "ignored"},
	}
	right := CreateTaskRequest{
		Type: "canvas_image", Prompt: "cat", IdempotencyKey: "k2", ClientTaskID: "c1",
		Input: map[string]any{"a": 1, "b": 2},
	}
	if TaskRequestHash(left) != TaskRequestHash(right) {
		t.Fatalf("hash should ignore key order and idempotencyKey")
	}
	right.Prompt = "dog"
	if TaskRequestHash(left) == TaskRequestHash(right) {
		t.Fatal("different prompt must change hash")
	}
}

func TestNormalizeIdempotencyKeyRejectsEmpty(t *testing.T) {
	if _, err := NormalizeIdempotencyKey("  "); err == nil {
		t.Fatal("expected empty key rejection")
	}
}
