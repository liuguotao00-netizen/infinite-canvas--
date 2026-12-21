package application

import (
	"math"
	"testing"
)

func TestReferenceVideoDurationOverflowMarksUnavailable(t *testing.T) {
	usage := referenceVideoUsageFromSlice([]any{
		map[string]any{"durationMs": float64(math.MaxInt64 - 10)},
		map[string]any{"durationMs": float64(100)},
	})
	if usage.AllDurationsKnown || usage.Seconds != 0 || usage.Count != 2 {
		t.Fatalf("overflow usage=%+v", usage)
	}
}
