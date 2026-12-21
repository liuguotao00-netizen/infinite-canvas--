package service

import (
	"testing"
)

func TestPriceTierSelectorOverlap(t *testing.T) {
	err := ValidatePriceTierSelectorOverlap([]map[string]any{
		{"vquality": "720p", "operation": "text_to_video"},
		{"operation": "text_to_video", "vquality": "720p"},
	})
	if err == nil {
		t.Fatal("expected overlapping price tiers to be rejected")
	}
}
