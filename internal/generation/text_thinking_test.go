package generation

import "testing"

func TestNormalizeTextThinkingConfigExpandsPreset(t *testing.T) {
	got, err := NormalizeTextThinkingConfig(&TextThinkingConfig{Preset: "openai-gpt5"}, "chat-completion", 16384)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Mode != ThinkingModeLevels || got.Switch.Kind != ThinkingSwitchEffortNone || got.Intensity.Kind != ThinkingIntensityEffort {
		t.Fatalf("preset was not expanded: %#v", got)
	}
	if got.Intensity.Values["max"] != "xhigh" {
		t.Fatalf("missing max mapping: %#v", got.Intensity.Values)
	}
}

func TestApplyTextThinkingWritesEffort(t *testing.T) {
	body := map[string]any{"model": "gpt-5"}
	input := Input{
		MaxOutputTokens: 16384,
		TextOptions:     TextOptions{ThinkingLevel: "high"},
		Config: Config{CapabilityConfig: &ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: &TextThinkingConfig{
			Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"},
			Switch:    ThinkingSwitchConfig{Kind: ThinkingSwitchEffortNone},
			Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort},
		}}}},
	}
	if !ApplyTextThinking(body, input, "chat-completion") {
		t.Fatal("expected thinking to be enabled")
	}
	if body["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort = %#v", body["reasoning_effort"])
	}
}

func TestApplyTextThinkingOmitsWhenUndeclared(t *testing.T) {
	body := map[string]any{}
	if ApplyTextThinking(body, Input{TextOptions: TextOptions{ThinkingLevel: "high"}}, "chat-completion") || len(body) != 0 {
		t.Fatalf("undeclared thinking must not write fields: %#v", body)
	}
}
func TestNormalizeTextThinkingConfigRejectsWireMismatch(t *testing.T) {
	_, err := NormalizeTextThinkingConfig(&TextThinkingConfig{Preset: "gemini-3-pro"}, "chat-completion", 16384)
	if err == nil {
		t.Fatal("expected gemini thinkingLevel to be rejected on chat-completion")
	}
}

func TestDefaultVideoProtocolExactMatch(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("minimax-video", "video", "video-01")
	if profile == nil || profile.Video == nil || profile.Video.DefaultResolution != "768P" || profile.Video.Duration.Selection != "enum" {
		t.Fatalf("expected minimax contract, got %#v", profile)
	}
	seedream := DefaultImageCapabilityConfig("volcengine-ark-image", seedream55Model)
	if seedream.MaxOutputs != 1 || seedream.Resolution.Default != "2k" || len(seedream.Size.Presets) == 0 {
		t.Fatalf("expected seedream 5.5 contract, got %#v", seedream)
	}
}
