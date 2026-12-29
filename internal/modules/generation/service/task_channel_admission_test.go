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

func TestVideoResolutionNameRequestRejects4K2160PSwapAndLegacyAliases(t *testing.T) {
	seedance := &channelsservice.VideoCapabilityConfig{Resolutions: []string{"480p", "720p", "1080p", "4k"}}
	if got := VideoResolutionNameRequest(seedance, "4K"); got != "4k" {
		t.Fatalf("VideoResolutionNameRequest(4K) = %q, want 4k", got)
	}
	if got := VideoResolutionNameRequest(seedance, "720"); got != "720p" {
		t.Fatalf("VideoResolutionNameRequest(720) = %q, want 720p", got)
	}
	for _, invalid := range []string{"2160p", "2160", "low", "medium", "high", "auto"} {
		if got := VideoResolutionNameRequest(seedance, invalid); got != "" {
			t.Fatalf("VideoResolutionNameRequest(%q) = %q, want empty", invalid, got)
		}
	}
	uhd := &channelsservice.VideoCapabilityConfig{Resolutions: []string{"720p", "2160p"}}
	if got := VideoResolutionNameRequest(uhd, "2160"); got != "2160p" {
		t.Fatalf("VideoResolutionNameRequest(2160) = %q, want 2160p", got)
	}
	if got := VideoResolutionNameRequest(uhd, "4k"); got != "" {
		t.Fatalf("VideoResolutionNameRequest(4k against 2160p) = %q, want empty", got)
	}
}

func TestValidateAudioModeAdmissionSingleAuthorityAndAgentMediaCommand(t *testing.T) {
	if err := channelsservice.ValidateAudioModeAdmission("tts", 1); err == nil {
		t.Fatal("tts with reference audio must fail")
	}
	if err := channelsservice.ValidateAudioModeAdmission("unified_edit", 0); err == nil {
		t.Fatal("unified_edit without reference audio must fail")
	}
	if err := channelsservice.ValidateAudioModeAdmission("unified_edit", 1); err != nil {
		t.Fatalf("unified_edit with reference audio failed: %v", err)
	}
	// Agent 音频建单入口直调唯一音频模式准入规则。
	if _, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode:            "audio",
		Selection:       AgentMediaModelSelection{LogicalModelID: "lm-audio"},
		Options:         map[string]any{"audioMode": "tts"},
		ReferenceAudios: []AgentMediaRef{{StorageKey: "resource:a1"}},
	}); err == nil {
		t.Fatal("BuildAgentMediaTaskRequest must reject tts with reference audio")
	}
	if _, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode:      "audio",
		Selection: AgentMediaModelSelection{LogicalModelID: "lm-audio"},
		Options:   map[string]any{"audioMode": "unified_edit"},
	}); err == nil {
		t.Fatal("BuildAgentMediaTaskRequest must reject unified_edit without reference audio")
	}
	if _, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode:            "audio",
		Selection:       AgentMediaModelSelection{LogicalModelID: "lm-audio"},
		Options:         map[string]any{"audioMode": "unified_edit"},
		ReferenceAudios: []AgentMediaRef{{StorageKey: "resource:a1"}},
	}); err != nil {
		t.Fatalf("BuildAgentMediaTaskRequest unified_edit with reference audio failed: %v", err)
	}
}
