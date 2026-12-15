package service

import "testing"

func TestBuildBillingQuoteContextVideoCanonicalKeys(t *testing.T) {
	got := BuildBillingQuoteContext(map[string]any{
		"size":               "16:9",
		"vquality":           "720p",
		"operation":          "text_to_video",
		"videoSeconds":       8,
		"videoGenerateAudio": "true",
	})
	if got["size"] != "16:9" {
		t.Fatalf("size = %#v", got)
	}
	if _, ok := got["ratio"]; ok {
		t.Fatalf("ratio must not be mirrored from size, got %#v", got)
	}
	if got["vquality"] != "720p" {
		t.Fatalf("vquality = %q", got["vquality"])
	}
	if got["operation"] != "text_to_video" {
		t.Fatalf("operation = %q", got["operation"])
	}
	if got["videoSeconds"] != "8" {
		t.Fatalf("videoSeconds = %#v", got)
	}
	if got["videoGenerateAudio"] != "true" {
		t.Fatalf("videoGenerateAudio = %q", got["videoGenerateAudio"])
	}
}

func TestBuildBillingQuoteContextRejectsModeAlias(t *testing.T) {
	got := BuildBillingQuoteContext(map[string]any{
		"mode":      "image_to_video",
		"videoMode": "std",
	})
	if got["operation"] != "" {
		t.Fatalf("expected empty operation without canonical key, got %q", got["operation"])
	}
}

func TestBuildBillingQuoteContextMapsImageParameters(t *testing.T) {
	got := BuildBillingQuoteContext(map[string]any{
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
