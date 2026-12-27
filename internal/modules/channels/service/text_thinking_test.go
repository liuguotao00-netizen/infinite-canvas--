package service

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

func TestThinkingIntentAutoAndDeepMapping(t *testing.T) {
	if err := ValidateThinkingLevelRequest(ThinkingIntentAuto); err != nil {
		t.Fatalf("auto intent should be valid: %v", err)
	}
	if err := ValidateThinkingLevelRequest(ThinkingIntentDeep); err != nil {
		t.Fatalf("deep intent should be valid: %v", err)
	}

	// ThinkingModeAlways 且无显式 Default（如 gemini-3-flash）时，auto 应映射到有效开启档位（medium）而非空。
	geminiFlash, err := NormalizeTextThinkingConfig(&TextThinkingConfig{Preset: "gemini-3-flash"}, "gemini", 16384)
	if err != nil {
		t.Fatal(err)
	}
	bodyAuto := map[string]any{}
	if !ApplyTextThinking(bodyAuto, Input{
		MaxOutputTokens: 16384,
		TextOptions:     TextOptions{ThinkingLevel: ThinkingIntentAuto},
		Config:          Config{CapabilityConfig: &ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: geminiFlash}}},
	}, "gemini") {
		t.Fatal("auto intent on always-thinking model should enable thinking")
	}
	genCfg, _ := bodyAuto["generationConfig"].(map[string]any)
	thinkCfg, _ := genCfg["thinkingConfig"].(map[string]any)
	if thinkCfg["thinkingLevel"] != ThinkingLevelMedium {
		t.Fatalf("auto intent level = %#v, want medium", thinkCfg["thinkingLevel"])
	}

	// deep 意图应映射到最高非 max 开启档（high）。
	gpt5, err := NormalizeTextThinkingConfig(&TextThinkingConfig{Preset: "openai-gpt5"}, "chat-completion", 16384)
	if err != nil {
		t.Fatal(err)
	}
	bodyDeep := map[string]any{"model": "gpt-5"}
	if !ApplyTextThinking(bodyDeep, Input{
		MaxOutputTokens: 16384,
		TextOptions:     TextOptions{ThinkingLevel: ThinkingIntentDeep},
		Config:          Config{CapabilityConfig: &ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: gpt5}}},
	}, "chat-completion") {
		t.Fatal("deep intent should enable thinking")
	}
	if bodyDeep["reasoning_effort"] != ThinkingLevelHigh {
		t.Fatalf("deep intent reasoning_effort = %#v, want high", bodyDeep["reasoning_effort"])
	}
}

func TestValidateAudioTaskEnforcesTTSAndUnifiedEditReferences(t *testing.T) {
	if err := ValidateTaskAgainstCapability(&Input{
		Mode:            "audio",
		Config:          Config{AudioMode: "tts"},
		ReferenceAudios: []Media{{StorageKey: "resource:a1"}},
	}); err == nil {
		t.Fatal("tts mode with reference audio must be rejected")
	}
	if err := ValidateTaskAgainstCapability(&Input{
		Mode:   "audio",
		Config: Config{AudioMode: "unified_edit"},
	}); err == nil {
		t.Fatal("unified_edit mode without reference audio must be rejected")
	}
	if err := ValidateTaskAgainstCapability(&Input{
		Mode:            "audio",
		Config:          Config{AudioMode: "unified_edit"},
		ReferenceAudios: []Media{{StorageKey: "resource:a1"}},
	}); err != nil {
		t.Fatalf("unified_edit with reference audio should pass: %v", err)
	}
	if err := ValidateTaskAgainstCapability(&Input{
		Mode:   "audio",
		Config: Config{AudioMode: "tts"},
	}); err != nil {
		t.Fatalf("tts without reference audio should pass: %v", err)
	}
}
