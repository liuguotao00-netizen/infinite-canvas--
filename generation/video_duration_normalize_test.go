package generation

import "testing"

func TestNormalizeVideoDurationConfigEmptySelectionWithValues(t *testing.T) {
	got := NormalizeVideoDurationConfig(VideoDurationConfig{Selection: "", Values: []int{5, 10}, Default: 5, Min: 1, Max: 10})
	if got.Selection != "enum" || len(got.Values) != 2 || got.Default != 5 || got.Min != 0 || got.Max != 0 {
		t.Fatalf("got=%#v", got)
	}
}

func TestNormalizeVideoDurationConfigEmptySelectionToRange(t *testing.T) {
	got := NormalizeVideoDurationConfig(VideoDurationConfig{Selection: "", Min: 1, Max: 10, Default: 5})
	if got.Selection != "range" || got.Min != 1 || got.Max != 10 || got.Step != 1 || got.Default != 5 || len(got.Values) != 0 {
		t.Fatalf("got=%#v", got)
	}
}

func TestNormalizeVideoCapabilityContractOperationsFromModeLimits(t *testing.T) {
	video := &VideoCapabilityConfig{
		Duration: VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
		ModeLimits: map[string]VideoModeLimit{
			"image_to_video": {},
			"text_to_video":  {},
		},
	}
	NormalizeVideoCapabilityContract(video)
	if len(video.Operations) != 2 || video.DefaultOperation != "image_to_video" {
		t.Fatalf("operations=%v default=%q", video.Operations, video.DefaultOperation)
	}
}

func TestNormalizeVideoCapabilityContractDoesNotInventOperations(t *testing.T) {
	video := &VideoCapabilityConfig{
		Duration: VideoDurationConfig{Selection: "", Values: []int{5, 10}, Default: 5},
	}
	NormalizeVideoCapabilityContract(video)
	if video.Duration.Selection != "enum" {
		t.Fatalf("duration=%#v", video.Duration)
	}
	if len(video.Operations) != 0 {
		t.Fatalf("invented operations=%v", video.Operations)
	}
}

func TestNormalizeVideoCapabilityContractHealsOrphanScreenDefaults(t *testing.T) {
	video := &VideoCapabilityConfig{
		Duration:          VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
		Ratios:            []string{"16:9", "9:16"},
		DefaultRatio:      "1:1",
		Resolutions:       []string{},
		DefaultResolution: "1080p",
		Operations:        []string{"text_to_video"},
		DefaultOperation:  "text_to_video",
	}
	NormalizeVideoCapabilityContract(video)
	if video.DefaultRatio != "16:9" {
		t.Fatalf("defaultRatio=%q", video.DefaultRatio)
	}
	if video.DefaultResolution != "" {
		t.Fatalf("defaultResolution should clear when list empty: %q", video.DefaultResolution)
	}
}
