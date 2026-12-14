package service

import "testing"

func TestBuildBillingQuoteContextVideoCanonicalKeys(t *testing.T) {
	got := BuildBillingQuoteContext("video", map[string]any{
		"size":               "16:9",
		"resolution":         "720P",
		"vquality":           "720p",
		"operation":          "text_to_video",
		"seconds":            8,
		"videoGenerateAudio": "true",
	})
	if got["ratio"] != "16:9" || got["size"] != "16:9" {
		t.Fatalf("ratio/size = %#v", got)
	}
	if got["resolution"] != "720p" {
		t.Fatalf("resolution = %q", got["resolution"])
	}
	if got["operation"] != "text_to_video" {
		t.Fatalf("operation = %q", got["operation"])
	}
	if got["seconds"] != "8" || got["videoSeconds"] != "8" {
		t.Fatalf("seconds = %#v", got)
	}
	if got["videoGenerateAudio"] != "true" {
		t.Fatalf("videoGenerateAudio = %q", got["videoGenerateAudio"])
	}
}

func TestBuildBillingQuoteContextRejectsModeAlias(t *testing.T) {
	got := BuildBillingQuoteContext("video", map[string]any{
		"mode":      "image_to_video",
		"videoMode": "std",
	})
	if got["operation"] != "" {
		t.Fatalf("expected empty operation without canonical key, got %q", got["operation"])
	}
}

func TestBuildBillingQuoteContextMapsImageParameters(t *testing.T) {
	got := BuildBillingQuoteContext("image", map[string]any{
		"imageParameters": map[string]any{
			"size":            "1024x1024",
			"quality":         "high",
			"imageResolution": "2k",
		},
	})
	if got["size"] != "1024x1024" || got["quality"] != "high" || got["imageResolution"] != "2k" {
		t.Fatalf("got=%#v", got)
	}
}
