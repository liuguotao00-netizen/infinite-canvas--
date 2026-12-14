package generation

import "testing"

func TestFinishImageRequestResolvesDeclaredPixels(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-1")
	profile.Image.ResolutionUsesQuality = true
	profile.Image.Quality = ImageQualityConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"}
	input := &Input{Mode: "image", Prompt: "a cat", Config: Config{
		InterfaceType:    "openai-image",
		CapabilityConfig: profile,
		Size:             "16:9",
		Quality:          "4k",
	}}
	if err := FinishMediaRequest(input); err != nil {
		t.Fatal(err)
	}
	if input.Config.Size != "3840x2160" {
		t.Fatalf("size = %s", input.Config.Size)
	}
}

func TestFinishImageRequestRejectsUnmappedRatio(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-1")
	profile.Image.Quality = ImageQualityConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"}
	input := &Input{Mode: "image", Config: Config{
		InterfaceType:    "openai-image",
		CapabilityConfig: profile,
		Size:             "7:5",
		Quality:          "2k",
	}}
	if err := FinishMediaRequest(input); err == nil {
		t.Fatal("expected unmapped ratio to be rejected")
	}
}

func TestFinishImageRequestRejectsMissingPresetTable(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-1")
	profile.Image.Size.Presets = nil
	input := &Input{Mode: "image", Config: Config{
		InterfaceType:    "openai-image",
		CapabilityConfig: profile,
		Size:             "16:9",
		Quality:          "2k",
	}}
	if err := FinishMediaRequest(input); err == nil {
		t.Fatal("expected missing pixel presets to be rejected")
	}
}

func TestFinishVideoRequestUsesSingleDeclaredResolution(t *testing.T) {
	profile := &ModelCapabilityConfig{Version: 1, Video: &VideoCapabilityConfig{
		Duration:          VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
		Resolutions:       []string{"720p"},
		DefaultResolution: "720p",
		Ratios:            []string{"16:9"},
		DefaultRatio:      "16:9",
		Operations:        []string{"text_to_video"},
		DefaultOperation:  "text_to_video",
	}}
	supported := true
	profile.Video.DurationSupported = &supported
	input := &Input{Mode: "video", Prompt: "a cat", Config: Config{
		CapabilityConfig: profile,
		VideoSeconds:     "5",
		Size:             "16:9",
		VQuality:         "1080p",
	}}
	if err := FinishMediaRequest(input); err != nil {
		t.Fatal(err)
	}
	if input.Config.VQuality != "720p" {
		t.Fatalf("resolution = %s", input.Config.VQuality)
	}
}
