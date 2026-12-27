package agentbudget

import (
	"math"
	"testing"
)

func TestCreditsToMicrocredits(t *testing.T) {
	valid := map[float64]int64{
		0:        0,
		0.1:      100_000,
		0.05:     50_000,
		1:        1_000_000,
		200:      200_000_000,
		1.2345:   1_234_500,
		0.000001: 1,
	}
	for credits, want := range valid {
		got, err := CreditsToMicrocredits(credits)
		if err != nil || got != want {
			t.Fatalf("credits=%v got=%d want=%d err=%v", credits, got, want, err)
		}
	}
	invalid := []float64{-1, math.NaN(), math.Inf(1), 1.2345678, 1_000_001, 1e20}
	for _, credits := range invalid {
		if _, err := CreditsToMicrocredits(credits); err == nil {
			t.Fatalf("credits=%v 应被拒绝", credits)
		}
	}
}
