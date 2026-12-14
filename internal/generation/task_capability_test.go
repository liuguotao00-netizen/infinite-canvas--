package generation

import (
	"testing"

	"mfncanvas/internal/protocol"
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
	if err := ValidateTaskAgainstCapability(input); err == nil {
		t.Fatal("expected 5s to be rejected for gemini-veo")
	}
	input.Config.VideoSeconds = "6"
	input.Config.Size = "16:9"
	if err := ValidateTaskAgainstCapability(input); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTextTaskRejectsImagesWhenDisabled(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("openai-chat", "text", "gpt-5")
	input := &Input{Mode: "text", Prompt: "hi", ReferenceImages: []Media{{URL: "https://example.test/a.png"}}, Config: Config{CapabilityConfig: profile}}
	if err := ValidateTaskAgainstCapability(input); err == nil {
		t.Fatal("expected image references to be rejected")
	}
}
