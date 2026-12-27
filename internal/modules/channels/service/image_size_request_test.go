package service

import "testing"

func TestValidateImageTaskWithResolvedSizeResolvesDeclaredPixels(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-1")
	profile.Image.ResolutionUsesQuality = true
	profile.Image.Quality = ImageQualityConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"}
	input := &Input{Mode: "image", Prompt: "a cat", Config: Config{
		InterfaceType: "openai-image",
		Model:         "gpt-image-1",
		Size:          "16:9",
		Quality:       "4k",
		Count:         "1",
	}}
	raw := map[string]any{"config": map[string]any{"size": "16:9", "quality": "4k"}}
	if err := ValidateImageTaskWithResolvedSize(raw, input, profile.Image); err != nil {
		t.Fatal(err)
	}
	if input.Config.Size != "3840x2160" {
		t.Fatalf("size = %s", input.Config.Size)
	}
	if raw["config"].(map[string]any)["size"] != "3840x2160" {
		t.Fatalf("config size = %v", raw["config"].(map[string]any)["size"])
	}
}

func TestImageQualityDoesNotSelectResolutionPresets(t *testing.T) {
	profile := &ImageCapabilityConfig{
		Size: ImageSizeConfig{
			Parameter: "size",
			Values:    []string{"1536x1024", "2496x1664", "3504x2336"},
			Default:   "2496x1664",
			Presets: []ImageSizePreset{
				{Tier: "1k", Ratio: "3:2", Size: "1536x1024", Width: 1536, Height: 1024},
				{Tier: "2k", Ratio: "3:2", Size: "2496x1664", Width: 2496, Height: 1664},
				{Tier: "4k", Ratio: "3:2", Size: "3504x2336", Width: 3504, Height: 2336},
			},
		},
		Resolution: ImageResolutionConfig{Supported: false, Default: "auto"},
		Quality:    ImageQualityConfig{Supported: true, Values: []string{"low", "medium", "high"}, Default: "medium"},
		MaxOutputs: 4,
	}
	if singlePresetTier(profile.Size.Presets) != "" {
		t.Fatal("mixed preset tiers must stay distinct")
	}
	if got := imageSizeValueForDeclaredPreset(profile, "2496x1664", "low"); got != "" {
		t.Fatalf("quality low selected preset size %s", got)
	}
	input := &Input{Mode: "image", Prompt: "local test", Config: Config{
		InterfaceType: "openai-image",
		Model:         "test",
		Size:          "2496x1664",
		Quality:       "low",
		Count:         "1",
	}}
	raw := map[string]any{"config": map[string]any{"size": "2496x1664", "quality": "low"}}
	if err := ValidateImageTaskWithResolvedSize(raw, input, profile); err != nil {
		t.Fatal(err)
	}
	if input.Config.Size != "2496x1664" || input.Config.Quality != "low" {
		t.Fatalf("quality changed size or value: size=%s quality=%s", input.Config.Size, input.Config.Quality)
	}
	if raw["config"].(map[string]any)["size"] != "2496x1664" {
		t.Fatalf("config size = %v", raw["config"].(map[string]any)["size"])
	}
}

func TestImageSizePresetReadyErrorRejectsMissingTable(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-1")
	profile.Image.Resolution = ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"}
	profile.Image.Size.Presets = nil
	if err := ImageSizePresetReadyError(profile.Image, "openai-image"); err == nil {
		t.Fatal("expected missing pixel presets to be rejected")
	}
}

func TestImagePresetSelectionTierRejectsLegacyQualityAliases(t *testing.T) {
	profile := &ImageCapabilityConfig{
		Resolution: ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k", "4k"}, Default: "2k"},
	}
	for _, legacy := range []string{"low", "medium", "high"} {
		if tier := imagePresetSelectionTier(profile, legacy); tier != "" {
			t.Fatalf("legacy alias %q must not map to resolution tier %q", legacy, tier)
		}
	}
	if tier := imagePresetSelectionTier(profile, "2k"); tier != "2k" {
		t.Fatalf("canonical tier 2k = %q", tier)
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
	if err := ValidateVideoTask(profile.Video, input); err == nil {
		t.Fatal("1080p is not a declared resolution")
	}
	if input.Config.VQuality != "1080p" || input.Config.VideoSeconds != "5" {
		t.Fatalf("validation rewrote the request: seconds=%s vquality=%s", input.Config.VideoSeconds, input.Config.VQuality)
	}
	ApplyFixedVideoResolution(input, profile.Video)
	if err := ValidateVideoTask(profile.Video, input); err != nil {
		t.Fatal(err)
	}
	if input.Config.VQuality != "720p" {
		t.Fatalf("resolution = %s", input.Config.VQuality)
	}
}
