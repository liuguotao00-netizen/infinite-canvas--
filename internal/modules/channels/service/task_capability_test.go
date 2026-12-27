package service

import (
	"strings"
	"testing"

	"mfncanvas/internal/shared/protocol"
)

func TestAssignVideoDraftKeepsDeclaredResolutions(t *testing.T) {
	video := &VideoCapabilityConfig{Resolutions: []string{"360p", "720p", "1080p"}}
	AssignVideoDraft(video, protocol.VideoDraftCapability{Resolution: "360p", FinalResolutions: []string{"720p", "1080p", "360p"}}, true)
	if video.Draft == nil || video.Draft.Resolution != "360p" || len(video.Draft.FinalResolutions) != 2 {
		t.Fatalf("draft = %#v", video.Draft)
	}
}

func TestValidateVideoTaskRejectsDurationAndRatio(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	input := &Input{Mode: "video", Prompt: "a cat", Config: Config{CapabilityConfig: profile, VideoSeconds: "5", Size: "1:1", VQuality: "720p"}}
	if err := ValidateVideoTask(profile.Video, input); err == nil {
		t.Fatal("expected 5s to be rejected for gemini-veo")
	}
	if input.Config.VideoSeconds != "5" {
		t.Fatalf("duration rewritten to %q", input.Config.VideoSeconds)
	}
	input.Config.VideoSeconds = "6"
	input.Config.Size = "16:9"
	if err := ValidateVideoTask(profile.Video, input); err != nil {
		t.Fatal(err)
	}
}

func TestValidateVideoTaskRejectsDurationOutsideDeclaredList(t *testing.T) {
	profile := &VideoCapabilityConfig{
		Duration:          VideoDurationConfig{Selection: "enum", Values: []int{5, 10}, Default: 5},
		Resolutions:       []string{"720p"},
		DefaultResolution: "720p",
		Ratios:            []string{"16:9"},
		DefaultRatio:      "16:9",
		Operations:        []string{"text_to_video"},
		DefaultOperation:  "text_to_video",
	}
	supported := true
	profile.DurationSupported = &supported
	input := &Input{Mode: "video", Prompt: "a cat", Config: Config{VideoSeconds: "7", Size: "16:9", VQuality: "720p"}}
	err := ValidateVideoTask(profile, input)
	if err == nil || !strings.Contains(err.Error(), "7") {
		t.Fatalf("ValidateVideoTask() error = %v, want duration 7 rejected", err)
	}
	if input.Config.VideoSeconds != "7" {
		t.Fatalf("duration clamped to %q", input.Config.VideoSeconds)
	}
	input.Config.VideoSeconds = "abc"
	if err := ValidateVideoTask(profile, input); err == nil || input.Config.VideoSeconds != "abc" {
		t.Fatalf("invalid duration error = %v, seconds = %q", err, input.Config.VideoSeconds)
	}
	profile.Duration = VideoDurationConfig{Selection: "range", Min: 4, Max: 10, Step: 2, Default: 4}
	input.Config.VideoSeconds = "5"
	if err := ValidateVideoTask(profile, input); err == nil || input.Config.VideoSeconds != "5" {
		t.Fatalf("off-step duration error = %v, seconds = %q", err, input.Config.VideoSeconds)
	}
	input.Config.VideoSeconds = "6"
	if err := ValidateVideoTask(profile, input); err != nil {
		t.Fatal(err)
	}
}

func TestValidateVideoTaskResolutionOnlyTreatsPSuffixAsSameValue(t *testing.T) {
	profile := &VideoCapabilityConfig{
		Duration:          VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
		Resolutions:       []string{"720p", "1440p", "2160p"},
		DefaultResolution: "720p",
		Ratios:            []string{"16:9"},
		Operations:        []string{"text_to_video"},
		DefaultOperation:  "text_to_video",
	}
	supported := true
	profile.DurationSupported = &supported
	input := &Input{Mode: "video", Prompt: "a cat", Config: Config{VideoSeconds: "5", Size: "16:9", VQuality: "720"}}
	if err := ValidateVideoTask(profile, input); err != nil {
		t.Fatal(err)
	}
	if input.Config.VQuality != "720" {
		t.Fatalf("p-suffix match rewrote vquality to %q", input.Config.VQuality)
	}
	input.Config.VQuality = "2160"
	if err := ValidateVideoTask(profile, input); err != nil {
		t.Fatal(err)
	}
	for _, quality := range []string{"2K", "2k", "4k"} {
		input.Config.VQuality = quality
		if err := ValidateVideoTask(profile, input); err == nil {
			t.Fatalf("accepted %s as a declared resolution", quality)
		}
		if input.Config.VQuality != quality {
			t.Fatalf("resolution %s rewritten to %q", quality, input.Config.VQuality)
		}
	}
}

func TestApplyAutoDLVideoScreenSpecLeavesUnknownResolution(t *testing.T) {
	profile := &VideoCapabilityConfig{
		Duration:          VideoDurationConfig{Selection: "enum", Values: []int{6}, Default: 6},
		Resolutions:       []string{"768p横", "768p竖"},
		DefaultResolution: "768p横",
		FixedScreenSpec:   &VideoScreenSpecConfig{Resolutions: []string{"768p横", "768p竖"}, DefaultResolution: "768p横"},
		Operations:        []string{"text_to_video"},
		DefaultOperation:  "text_to_video",
	}
	supported := true
	profile.DurationSupported = &supported
	input := &Input{Mode: "video", Prompt: "test", Config: Config{Size: "16:9", VQuality: "auto", VideoSeconds: "6"}}
	ApplyAutoDLVideoScreenSpec(input, profile)
	if input.Config.Size != "" || input.Config.VQuality != "768p横" {
		t.Fatalf("auto screen spec = size %q vquality %q", input.Config.Size, input.Config.VQuality)
	}
	if err := ValidateVideoTask(profile, input); err != nil {
		t.Fatal(err)
	}
	input.Config.VQuality = "unsupported"
	ApplyAutoDLVideoScreenSpec(input, profile)
	if input.Config.VQuality != "unsupported" {
		t.Fatalf("explicit resolution rewritten to %q", input.Config.VQuality)
	}
	if err := ValidateVideoTask(profile, input); err == nil {
		t.Fatal("accepted an undeclared resolution")
	}
}

func TestValidateTextTaskRejectsImagesWhenDisabled(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-chat", "text", "gpt-5")
	input := &Input{Mode: "text", Prompt: "hi", ReferenceImages: []Media{{URL: "https://example.test/a.png"}}, Config: Config{CapabilityConfig: profile}}
	if err := ValidateTaskAgainstCapability(input); err == nil {
		t.Fatal("expected image references to be rejected")
	}
}

func TestValidateTextTaskCountsStructuredMessageMedia(t *testing.T) {
	profile := &ModelCapabilityConfig{
		Version: 1,
		Text:    &TextCapabilityConfig{References: TextReferenceConfig{MaxImages: 1, MaxVideos: 1}},
	}
	message := func(partType string) []TextMessage {
		return []TextMessage{{Role: "user", Content: []any{map[string]any{"type": partType, "image_url": map[string]any{"url": "resource:a"}}}}}
	}
	input := &Input{Mode: "text", Prompt: "hi", Config: Config{CapabilityConfig: profile}, Messages: message("image_url")}
	if err := ValidateTaskAgainstCapability(input); err != nil {
		t.Fatalf("one message image should pass: %v", err)
	}
	input.Messages = append(input.Messages, message("image_url")...)
	if err := ValidateTaskAgainstCapability(input); err == nil {
		t.Fatal("two message images must be rejected")
	}
	video := &Input{Mode: "text", Prompt: "hi", Config: Config{CapabilityConfig: profile}, Messages: message("video_url")}
	if err := ValidateTaskAgainstCapability(video); err != nil {
		t.Fatalf("one message video should pass: %v", err)
	}
	video.Messages = append(video.Messages, message("video_url")...)
	if err := ValidateTaskAgainstCapability(video); err == nil {
		t.Fatal("two message videos must be rejected")
	}
}

func TestValidateVideoTaskModeImageLimitIsIntersection(t *testing.T) {
	durationSupported := false
	profile := &VideoCapabilityConfig{
		DurationSupported: &durationSupported,
		References:        VideoReferenceConfig{MaxImages: 4},
		Operations:        []string{"reference_to_video"},
		ModeLimits: map[string]VideoModeLimit{
			"reference_to_video": {MaxImages: 2},
		},
	}
	input := &Input{Mode: "video", Prompt: "hi", Metadata: map[string]interface{}{"videoEditOperation": "reference_to_video"}, ReferenceImages: []Media{{URL: "https://example.test/a.png"}, {URL: "https://example.test/b.png"}}, Config: Config{VideoSeconds: "5"}}
	if err := ValidateVideoTask(profile, input); err != nil {
		t.Fatalf("within intersection should pass: %v", err)
	}
	input.ReferenceImages = append(input.ReferenceImages, Media{URL: "https://example.test/c.png"})
	if err := ValidateVideoTask(profile, input); err == nil {
		t.Fatal("exceeding mode maxImages must be rejected")
	}
	// 模式未声明正数 maxImages 时沿用模型上限，不视为 0。
	profile.ModeLimits["reference_to_video"] = VideoModeLimit{}
	if err := ValidateVideoTask(profile, input); err != nil {
		t.Fatalf("unspecified mode maxImages should use model limit: %v", err)
	}
}
