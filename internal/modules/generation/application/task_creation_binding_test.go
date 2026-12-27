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

func TestReferenceVideoUsageSumsPerVideoCeilSecondsMatchingQuote(t *testing.T) {
	usage := referenceVideoUsageFromSlice([]any{
		map[string]any{"durationMs": int64(1500)},
		map[string]any{"durationMs": int64(1500)},
	})
	if !usage.AllDurationsKnown || usage.Count != 2 || usage.Seconds != 4 {
		t.Fatalf("per-video ceil seconds = %+v, want count=2 seconds=4", usage)
	}
	unknown := referenceVideoUsageFromSlice([]any{
		map[string]any{"durationMs": int64(1500)},
		map[string]any{"storageKey": "resource:v2"},
	})
	if unknown.AllDurationsKnown || unknown.Seconds != 0 || unknown.Count != 2 {
		t.Fatalf("missing duration must keep quote rejection: %+v", unknown)
	}
}
