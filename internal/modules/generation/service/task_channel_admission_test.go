package service

import (
	channelsservice "mfncanvas/internal/modules/channels/service"

	"testing"
)

func TestQuoteInputNormalizesVideoOptionScalars(t *testing.T) {
	input := channelsservice.QuoteInput(channelsservice.ModelRequestIntent{
		Capability: "video",
		Operation:  "text_to_video",
		Inputs:     map[string]int{"image": 0, "video": 0, "audio": 0},
		Options: map[string]any{
			"size":               "1:1",
			"videoSeconds":       5,
			"vquality":           "720p",
			"videoGenerateAudio": true,
			"videoWatermark":     false,
		},
	}, "Happywan")
	if _, err := channelsservice.GenerationInputFromTaskMap(input); err != nil {
		t.Fatalf("generationInputFromTaskMap() error = %v", err)
	}
	cfg, _ := input["config"].(map[string]any)
	if cfg["videoSeconds"] != "5" || cfg["videoGenerateAudio"] != "true" || cfg["videoWatermark"] != "false" {
		t.Fatalf("config = %#v", cfg)
	}
}
