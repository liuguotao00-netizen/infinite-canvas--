package generation

import "testing"

func TestBuildProtocolImageParameters_mergesDefaultsAndOverrides(t *testing.T) {
	enabled := true
	input := Input{
		Mode: "image",
		Config: Config{
			Size:    "16:9",
			Quality: "high",
			Count:   "2",
			CapabilityConfig: &ModelCapabilityConfig{
				Version: 1,
				Image: &ImageCapabilityConfig{
					Size: ImageSizeConfig{Parameter: "aspect_ratio"},
					Quality: ImageQualityConfig{
						Supported: true,
					},
					Parameters: []ImageProtocolParameter{
						{Name: "stylize", Type: "integer", Default: 100, Enabled: &enabled},
						{Name: "count", Binding: "imageCount", Type: "integer", Default: 1, Enabled: &enabled},
					},
				},
			},
		},
		ImageParameters: map[string]any{"stylize": 250},
	}
	params := BuildProtocolImageParameters(input)
	if params["aspect_ratio"] != "16:9" {
		t.Fatalf("expected aspect_ratio, got %#v", params["aspect_ratio"])
	}
	if params["quality"] != "high" {
		t.Fatalf("expected quality high, got %#v", params["quality"])
	}
	if params["stylize"] != 250 {
		t.Fatalf("override stylize, got %#v", params["stylize"])
	}
	if params["count"] != 2 {
		t.Fatalf("expected count 2, got %#v", params["count"])
	}
}