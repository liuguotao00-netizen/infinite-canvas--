package service

import "testing"

func TestBuildAgentMediaTaskRequestVideoOperationAndAudioMapping(t *testing.T) {
	req, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		RunID: "run-1", ProjectID: "proj-1", NodeID: "node-1", Mode: "video", Prompt: "demo",
		Selection:       AgentMediaModelSelection{LogicalModelID: "lm-video"},
		Options:         map[string]any{"seconds": 6, "size": "1280x720", "generateAudio": true},
		ReferenceImages: []AgentMediaRef{{StorageKey: "resource:r1", MimeType: "image/png"}},
	})
	if err != nil {
		t.Fatalf("build video request: %v", err)
	}
	if req.Type != "canvas_video" || req.Operation != "image_to_video" || req.LogicalModelID != "lm-video" {
		t.Fatalf("unexpected video request: %+v", req)
	}
	cfg, _ := req.Input["config"].(map[string]any)
	if cfg["videoSeconds"] != "6" || cfg["videoGenerateAudio"] != "true" {
		t.Fatalf("unexpected video config: %+v", cfg)
	}

	audioReq, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		RunID: "run-1", ProjectID: "proj-1", NodeID: "node-2", Mode: "audio", Prompt: "hello",
		Selection: AgentMediaModelSelection{ChannelID: "ch-1", ModelKey: "tts-1"},
		Options:   map[string]any{"voice": "alloy", "audioFormat": "mp3"},
	})
	if err != nil {
		t.Fatalf("build audio request: %v", err)
	}
	audioCfg, _ := audioReq.Input["config"].(map[string]any)
	if audioCfg["audioMode"] != "tts" || audioCfg["audioVoice"] != "alloy" || audioCfg["audioFormat"] != "mp3" {
		t.Fatalf("unexpected audio config: %+v", audioCfg)
	}

	if _, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode:      "image",
		Selection: AgentMediaModelSelection{LogicalModelID: "lm-1", ChannelID: "ch-1", ModelKey: "m1"},
	}); err == nil {
		t.Fatal("mutually exclusive logicalModelId and channelId/modelKey must fail")
	}

	// 音频模式准入：tts 禁止携带参考音频；unified_edit 必须携带参考音频。
	if _, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode: "audio", Prompt: "hello",
		Selection:       AgentMediaModelSelection{ChannelID: "ch-1", ModelKey: "seed-audio-1.0"},
		Options:         map[string]any{"audioMode": "tts"},
		ReferenceAudios: []AgentMediaRef{{StorageKey: "resource:a1"}},
	}); err == nil {
		t.Fatal("tts mode with reference audio must be rejected")
	}
	if _, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode: "audio", Prompt: "edit voice",
		Selection: AgentMediaModelSelection{ChannelID: "ch-1", ModelKey: "seed-audio-1.0"},
		Options:   map[string]any{"audioMode": "unified_edit"},
	}); err == nil {
		t.Fatal("unified_edit mode without reference audio must be rejected")
	}
	editReq, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
		Mode: "audio", Prompt: "edit voice",
		Selection:       AgentMediaModelSelection{ChannelID: "ch-1", ModelKey: "seed-audio-1.0"},
		Options:         map[string]any{"audioMode": "unified_edit"},
		ReferenceAudios: []AgentMediaRef{{StorageKey: "resource:a1"}},
	})
	if err != nil {
		t.Fatalf("unified_edit with reference audio should pass: %v", err)
	}
	editCfg, _ := editReq.Input["config"].(map[string]any)
	if editCfg["audioMode"] != "unified_edit" {
		t.Fatalf("expected audioMode=unified_edit, got %#v", editCfg["audioMode"])
	}
}
