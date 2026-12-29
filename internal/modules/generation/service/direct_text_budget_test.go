package service

import "testing"

func TestResolveEffectiveStepMaxOutputTokens(t *testing.T) {
	if got := ResolveEffectiveStepMaxOutputTokens(0, 4096, 16384, false); got != 4096 {
		t.Fatalf("normal mode should honor stepMaxOutputTokens=4096, got %d", got)
	}
	if got := ResolveEffectiveStepMaxOutputTokens(12000, 4096, 16384, false); got != 4096 {
		t.Fatalf("normal mode should cap requested to stepMaxOutputTokens=4096, got %d", got)
	}
	if got := ResolveEffectiveStepMaxOutputTokens(0, 4096, 16384, true); got != 8192 {
		t.Fatalf("boost mode with 4096 base should double to 8192, got %d", got)
	}
	if got := ResolveEffectiveStepMaxOutputTokens(0, 20000, 65536, true); got != 32768 {
		t.Fatalf("boost mode should clamp to hard cap 32768, got %d", got)
	}
	if got := ResolveEffectiveStepMaxOutputTokens(0, 8192, 12000, true); got != 12000 {
		t.Fatalf("boost mode should clamp to modelCap=12000, got %d", got)
	}
}
