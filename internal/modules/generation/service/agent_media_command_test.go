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

func TestBuildAgentMediaTaskRequestVideoOperationPriorityAndInference(t *testing.T) {
	img1 := AgentMediaRef{StorageKey: "resource:img1", MimeType: "image/png"}
	img2 := AgentMediaRef{StorageKey: "resource:img2", MimeType: "image/png"}
	img3 := AgentMediaRef{StorageKey: "resource:img3", MimeType: "image/png"}
	vid1 := AgentMediaRef{StorageKey: "resource:vid1", MimeType: "video/mp4"}
	aud1 := AgentMediaRef{StorageKey: "resource:aud1", MimeType: "audio/mpeg"}

	cases := []struct {
		name         string
		operation    string
		options      map[string]any
		images       []AgentMediaRef
		videos       []AgentMediaRef
		audios       []AgentMediaRef
		wantOp       string
		wantMetaOp   string
		wantMetaEdit string
	}{
		{
			name:         "explicit req.Operation overrides inference and options",
			operation:    "reference_to_video",
			options:      map[string]any{"videoOperation": "image_to_video", "vquality": "1080p"},
			images:       []AgentMediaRef{img1},
			wantOp:       "reference_to_video",
			wantMetaOp:   "reference_to_video",
			wantMetaEdit: "reference_to_video",
		},
		{
			name:         "options videoOperation used when req.Operation is generic video",
			operation:    "video",
			options:      map[string]any{"videoOperation": "extend"},
			videos:       []AgentMediaRef{vid1},
			wantOp:       "extend",
			wantMetaOp:   "extend",
			wantMetaEdit: "extend",
		},
		{
			name:         "invalid req.Operation falls back to valid options videoOperation",
			operation:    "draft",
			options:      map[string]any{"videoOperation": "reference_to_video"},
			images:       []AgentMediaRef{img1},
			wantOp:       "reference_to_video",
			wantMetaOp:   "reference_to_video",
			wantMetaEdit: "reference_to_video",
		},
		{
			name:         "1 image plus reference audio infers reference_to_video instead of image_to_video",
			operation:    "video",
			images:       []AgentMediaRef{img1},
			audios:       []AgentMediaRef{aud1},
			wantOp:       "reference_to_video",
			wantMetaEdit: "reference_to_video",
		},
		{
			name:         "2 images plus reference audio infers reference_to_video instead of image_to_video",
			operation:    "",
			images:       []AgentMediaRef{img1, img2},
			audios:       []AgentMediaRef{aud1},
			wantOp:       "reference_to_video",
			wantMetaEdit: "reference_to_video",
		},
		{
			name:   "1 image only infers image_to_video",
			images: []AgentMediaRef{img1},
			wantOp: "image_to_video",
		},
		{
			name:   "2 images only infers image_to_video",
			images: []AgentMediaRef{img1, img2},
			wantOp: "image_to_video",
		},
		{
			name:   "more than 2 images infers reference_to_video",
			images: []AgentMediaRef{img1, img2, img3},
			wantOp: "reference_to_video",
		},
		{
			name:   "reference video infers reference_to_video",
			videos: []AgentMediaRef{vid1},
			wantOp: "reference_to_video",
		},
		{
			name:   "reference audio only infers audio_to_video",
			audios: []AgentMediaRef{aud1},
			wantOp: "audio_to_video",
		},
		{
			name:   "no references infers text_to_video",
			wantOp: "text_to_video",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := BuildAgentMediaTaskRequest(AgentMediaCommandInput{
				RunID: "run-1", ProjectID: "proj-1", NodeID: "node-v", Mode: "video",
				Operation: tc.operation, Prompt: "video prompt",
				Selection:       AgentMediaModelSelection{LogicalModelID: "lm-video"},
				Options:         tc.options,
				ReferenceImages: tc.images,
				ReferenceVideos: tc.videos,
				ReferenceAudios: tc.audios,
			})
			if err != nil {
				t.Fatalf("BuildAgentMediaTaskRequest failed: %v", err)
			}
			if req.Operation != tc.wantOp {
				t.Fatalf("Operation=%q, want %q", req.Operation, tc.wantOp)
			}
			cfg, _ := req.Input["config"].(map[string]any)
			if cfg["operation"] != tc.wantOp {
				t.Fatalf("config.operation=%#v, want %q", cfg["operation"], tc.wantOp)
			}
			if req.Input["operation"] != tc.wantOp {
				t.Fatalf("input.operation=%#v, want %q", req.Input["operation"], tc.wantOp)
			}
			meta, _ := req.Input["metadata"].(map[string]any)
			if tc.wantMetaOp != "" && meta["videoOperation"] != tc.wantMetaOp {
				t.Fatalf("metadata.videoOperation=%#v, want %q", meta["videoOperation"], tc.wantMetaOp)
			}
			if tc.wantMetaEdit != "" && meta["videoEditOperation"] != tc.wantMetaEdit {
				t.Fatalf("metadata.videoEditOperation=%#v, want %q", meta["videoEditOperation"], tc.wantMetaEdit)
			}
			if tc.options != nil && tc.options["vquality"] != nil && cfg["vquality"] != tc.options["vquality"] {
				t.Fatalf("config.vquality=%#v, want %#v", cfg["vquality"], tc.options["vquality"])
			}
		})
	}
}
