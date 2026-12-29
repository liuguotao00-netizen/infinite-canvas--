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

func TestValidateTextTaskAllowsLongMessagesCompactionWhileGuardingSinglePrompt(t *testing.T) {
	profile := &ModelCapabilityConfig{
		Version: 1,
		Text: &TextCapabilityConfig{
			References: TextReferenceConfig{PromptMaxChars: 32000, MaxImages: 1, MaxVideos: 0},
		},
	}
	longPrompt := strings.Repeat("历", 36000)

	// 单提示词（无 Messages）仍严格受 PromptMaxChars 限制。
	single := &Input{Mode: "text", Prompt: longPrompt, Config: Config{CapabilityConfig: profile}}
	if err := ValidateTaskAgainstCapability(single); err == nil || !strings.Contains(err.Error(), "32000") {
		t.Fatalf("expected single prompt > 32000 chars to be rejected, got err=%v", err)
	}

	// 携带 Messages 的多轮对话 / Compaction 摘要不受单框 32000 字符上限误杀。
	compaction := &Input{
		Mode:   "text",
		Prompt: longPrompt,
		Messages: []TextMessage{
			{Role: "system", Content: "请总结以下多轮历史"},
			{Role: "user", Content: longPrompt},
		},
		Config: Config{CapabilityConfig: profile},
	}
	if err := ValidateTaskAgainstCapability(compaction); err != nil {
		t.Fatalf("long messages compaction should not be blocked by single-prompt PromptMaxChars: %v", err)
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

func seedance25TestVideoProfile() *VideoCapabilityConfig {
	durationSupported := true
	video := &VideoCapabilityConfig{
		DurationSupported: &durationSupported,
		Duration:          VideoDurationConfig{Selection: "range", Min: 4, Max: 30, Step: 1, Default: 5},
		Resolutions:       []string{"480p", "720p", "1080p", "4k"},
		DefaultResolution: "720p",
		Ratios:            []string{"16:9", "9:16", "adaptive"},
		DefaultRatio:      "16:9",
		Operations:        []string{"text_to_video", "image_to_video", "reference_to_video"},
		DefaultOperation:  "text_to_video",
		References: VideoReferenceConfig{
			PromptMaxChars: 2000,
			MaxImages:      9,
			MaxVideos:      3,
			MaxAudios:      3,
		},
	}
	AssignVideoDraft(video, protocol.VideoDraftCapability{
		Resolution:       "480p",
		FinalResolutions: []string{"720p", "1080p", "4k"},
		ReferenceOnly:    true,
	}, true)
	return video
}

func TestVideoDraftCreateAppliesPreviewResolutionAndReferenceOnly(t *testing.T) {
	video := seedance25TestVideoProfile()
	profile := &ModelCapabilityConfig{Version: 1, Video: video}

	// 平铺 metadata["videoDraft"]=true + videoDraftReferenceOnly=true：空分辨率回落 480p 且允许占位/空提示词。
	input := &Input{
		Mode:            "video",
		Prompt:          "",
		ReferenceImages: []Media{{URL: "https://cdn.example/ref.png"}},
		Metadata: map[string]any{
			"videoDraft":              true,
			"videoDraftReferenceOnly": true,
		},
		Config: Config{
			CapabilityConfig: profile,
			VideoSeconds:     "5",
			Size:             "16:9",
			VQuality:         "",
		},
	}
	resolved, err := ResolveVideoDraftResolution(video, &protocol.VideoDraftRequest{Create: true}, input.Config.VQuality)
	if err != nil || resolved != "480p" {
		t.Fatalf("ResolveVideoDraftResolution(empty) = (%q, %v), want (480p, nil)", resolved, err)
	}
	if err := ValidateVideoTask(video, input); err != nil {
		t.Fatalf("reference-only draft with image should pass: %v", err)
	}
	if input.Config.VQuality != "480p" {
		t.Fatalf("ValidateVideoTask() VQuality = %q, want 480p", input.Config.VQuality)
	}

	// 创建样片显式传入非预览分辨率（如 720p）时，AdmitVideoTaskInput 与 ResolveVideoDraftResolution 均必须直接 400 拒绝，绝不静默改写。
	if _, err := ResolveVideoDraftResolution(video, &protocol.VideoDraftRequest{Create: true}, "720p"); err == nil {
		t.Fatal("ResolveVideoDraftResolution must reject explicit 720p for 480p draft")
	}
	if err := AdmitVideoTaskInput(map[string]any{
		"mode":     "video",
		"prompt":   "测试样片",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"vquality": "720p", "videoSeconds": "5", "size": "16:9"},
	}, "volcengine-ark-seedance-25", profile); err == nil {
		t.Fatal("AdmitVideoTaskInput must reject explicit 720p draft creation without silently rewriting to 480p")
	}

	// 无参考素材却标记 videoDraftReferenceOnly=true 必须拒绝。
	noRef := *input
	noRef.ReferenceImages = nil
	if err := ValidateVideoTask(video, &noRef); err == nil {
		t.Fatal("reference-only draft without reference media must be rejected")
	}

	// 模型未开启 ReferenceOnly 时，videoDraftReferenceOnly=true 必须拒绝。
	noRefCap := seedance25TestVideoProfile()
	noRefCap.Draft.ReferenceOnly = false
	if err := ValidateVideoTask(noRefCap, input); err == nil {
		t.Fatal("reference-only draft must be rejected when model Draft.ReferenceOnly is false")
	}

	// 创建样片仍须执行常规时长与分辨率校验。
	badDuration := *input
	badDuration.Config.VideoSeconds = "99"
	if err := ValidateVideoTask(video, &badDuration); err == nil {
		t.Fatal("draft creation with out-of-range duration must be rejected")
	}
	badPreviewRes := *input
	badPreviewRes.Config.VQuality = "720p"
	if err := ValidateVideoTask(video, &badPreviewRes); err == nil {
		t.Fatal("draft creation with non-draft resolution must be rejected")
	}

	// 模型未声明 Draft 时，携带 videoDraft=true 必须被拦截，不得绕过当作普通任务放行。
	noDraftVideo := seedance25TestVideoProfile()
	noDraftVideo.Draft = nil
	if err := ValidateVideoTask(noDraftVideo, input); err == nil {
		t.Fatal("draft request against model without Draft capability must be rejected")
	}
}

func TestVideoDraftFinalizeValidatesFinalResolutions(t *testing.T) {
	video := seedance25TestVideoProfile()
	profile := &ModelCapabilityConfig{Version: 1, Video: video}

	for _, tc := range []struct {
		name     string
		metadata map[string]any
		vquality string
		want     string
		wantErr  bool
	}{
		{
			name:     "720p allowed via providerTaskId",
			metadata: map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
			vquality: "720p",
			want:     "720p",
		},
		{
			name:     "1080P normalized via sourceTaskId precheck",
			metadata: map[string]any{"videoDraftSourceTaskId": "task_draft_1"},
			vquality: "1080P",
			want:     "1080p",
		},
		{
			name:     "4k allowed",
			metadata: map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
			vquality: "4K",
			want:     "4k",
		},
		{
			name:     "empty resolution falls back to first final resolution",
			metadata: map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
			vquality: "",
			want:     "720p",
		},
		{
			name:     "invalid 360p rejected",
			metadata: map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
			vquality: "360p",
			wantErr:  true,
		},
		{
			name:     "draft resolution 480p rejected for finalize",
			metadata: map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
			vquality: "480p",
			wantErr:  true,
		},
		{
			name:     "conflicting create and taskId rejected",
			metadata: map[string]any{"videoDraft": true, "videoDraftProviderTaskId": "cgt-draft-1"},
			vquality: "1080p",
			wantErr:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			taskMap := map[string]any{
				"mode":     "video",
				"metadata": tc.metadata,
				"config": map[string]any{
					"vquality":     tc.vquality,
					"videoSeconds": "5",
					"size":         "16:9",
				},
			}
			err := AdmitVideoTaskInput(taskMap, "volcengine-ark-seedance-25", profile)
			if (err != nil) != tc.wantErr {
				t.Fatalf("AdmitVideoTaskInput() err = %v, wantErr = %v", err, tc.wantErr)
			}
			if !tc.wantErr {
				cfg := taskMap["config"].(map[string]any)
				if cfg["vquality"] != tc.want {
					t.Fatalf("admitted vquality = %v, want %q", cfg["vquality"], tc.want)
				}
			}
		})
	}

	// 模型不支持 Draft 时，升成片请求也必须拒绝。
	noDraftProfile := &ModelCapabilityConfig{Version: 1, Video: seedance25TestVideoProfile()}
	noDraftProfile.Video.Draft = nil
	err := AdmitVideoTaskInput(map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
		"config":   map[string]any{"vquality": "1080p", "videoSeconds": "5"},
	}, "volcengine-ark-seedance-25", noDraftProfile)
	if err == nil {
		t.Fatal("finalize request against model without Draft capability must be rejected")
	}
}

func TestParseVideoDraftMetadataAndValidateRejectsNestedObjectsAndProviderOptionsBypass(t *testing.T) {
	video := seedance25TestVideoProfile()

	// B-P0-1：嵌套对象/非 bool 的 videoDraft 必须被 400 拦截，绝不可绕过常规视频校验。
	for _, badDraft := range []any{
		map[string]any{"taskId": "fake"},
		map[string]any{"create": true},
		"true",
		1,
		&protocol.VideoDraftRequest{Create: true},
		protocol.VideoDraftRequest{TaskID: "fake"},
	} {
		if _, err := ParseVideoDraftMetadata(map[string]any{"videoDraft": badDraft}); err == nil {
			t.Fatalf("ParseVideoDraftMetadata accepted non-bool videoDraft %#v", badDraft)
		}
		err := ValidateVideoTask(video, &Input{
			Mode:     "video",
			Prompt:   "尝试绕过",
			Metadata: map[string]any{"videoDraft": badDraft},
			Config:   Config{VideoSeconds: "999", Size: "16:9", VQuality: "1080p"},
		})
		if err == nil {
			t.Fatalf("ValidateVideoTask accepted non-bool videoDraft %#v", badDraft)
		}
	}

	// 加固 A：videoDraftProviderTaskId / videoDraftSourceTaskId 存在且非 nil 时必须是 string，
	// 严禁把嵌套 map / 切片 / 数字强转成字符串导致误入升成片流程。
	for _, key := range []string{"videoDraftProviderTaskId", "videoDraftSourceTaskId"} {
		for _, badValue := range []any{
			map[string]any{"nested": 1},
			[]any{"cgt-1"},
			12345,
			true,
		} {
			if _, err := ParseVideoDraftMetadata(map[string]any{key: badValue}); err == nil {
				t.Fatalf("ParseVideoDraftMetadata accepted non-string %s=%#v", key, badValue)
			}
			// 即使另一个键合法，存在非 string 键时仍必须返回 400。
			otherKey := "videoDraftSourceTaskId"
			if key == otherKey {
				otherKey = "videoDraftProviderTaskId"
			}
			if _, err := ParseVideoDraftMetadata(map[string]any{otherKey: "cgt-ok", key: badValue}); err == nil {
				t.Fatalf("ParseVideoDraftMetadata ignored non-string %s=%#v when %s present", key, badValue, otherKey)
			}
		}
	}

	// B-P0-2：providerOptions 注入 draft / draft_task_id 必须被拦截。
	for _, injected := range []map[string]any{
		{"draft_task_id": "cgt-xxx"},
		{"draft": true},
		{"DRAFT": false},
		{"Draft_Task_Id": "cgt-upper"},
	} {
		err := ValidateVideoTask(video, &Input{
			Mode:   "video",
			Prompt: "普通视频夹带草稿参数",
			Metadata: map[string]any{
				"providerOptions": map[string]any{
					"volcengine-ark-seedance-25": injected,
				},
			},
			Config: Config{VideoSeconds: "5", Size: "16:9", VQuality: "720p"},
		})
		if err == nil {
			t.Fatalf("ValidateVideoTask accepted injected providerOptions %#v", injected)
		}
	}
}

func TestVideoResolution4KAnd2160PConsistencyAcrossPresetSpecAndSKU(t *testing.T) {
	// 1. Seedance 2.5 预设必须包含 "4k"。
	preset := DefaultModelCapabilityConfigForProtocol("volcengine-ark-seedance-25", "video", "doubao-seedance-2-5-260628")
	if preset == nil || preset.Video == nil || !containsCapabilityString(preset.Video.Resolutions, "4k") {
		t.Fatalf("seedance 2.5 preset must declare 4k resolution, got %#v", preset)
	}

	// 2. CapabilitySpecWithPriceTiers 对 4k 价档必须吐出 "4k"（绝不能扭曲为 2160p 或丢弃为 *）。
	spec, err := CapabilitySpecFromModelCapabilityConfig(preset, "video")
	if err != nil {
		t.Fatal(err)
	}
	cm := channelsdtoModelFor4KTest()
	tightened := CapabilitySpecWithPriceTiers(spec, cm, "channel")
	vqValues := tightened.Options["vquality"].Values
	has4K := false
	for _, v := range vqValues {
		if v == "2160p" {
			t.Fatalf("4k price tier must not be rewritten to 2160p: %#v", vqValues)
		}
		if v == "4k" {
			has4K = true
		}
	}
	if !has4K {
		t.Fatalf("CapabilitySpecWithPriceTiers missing 4k: %#v", vqValues)
	}

	// 3. SKU 选择器：4k/4K 精准命中 4k 价档，不命中 2160p；2160/2160p 绝不命中 4k；low/medium/high 旧别名不命中。
	tier4K := ChannelModelPriceTierForIntent(cm, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "4K"}})
	if tier4K == nil || tier4K.ID != "tier-4k" {
		t.Fatalf("4K intent matched tier = %#v, want tier-4k", tier4K)
	}
	if tier2160 := ChannelModelPriceTierForIntent(cm, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "2160p"}}); tier2160 != nil {
		t.Fatalf("2160p must not match 4k tier, got %#v", tier2160)
	}
	if MatchOptionConstraint("vquality", OptionConstraint{Values: []any{"4k"}}, "4kp") {
		t.Fatal("4kp must not match 4k in MatchOptionConstraint")
	}
	if !MatchOptionConstraint("vquality", OptionConstraint{Values: []any{"720p", "4k"}}, "4K") ||
		!MatchOptionConstraint("vquality", OptionConstraint{Values: []any{"720p", "4k"}}, "720") {
		t.Fatal("MatchOptionConstraint must accept canonical 4K and 720")
	}
	for _, legacy := range []string{"low", "medium", "high"} {
		if got := ChannelModelPriceTierForIntent(cm, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": legacy}}); got != nil {
			t.Fatalf("legacy alias %q must not match any tier, got %#v", legacy, got)
		}
		if got := MatchVideoResolution(preset.Video, legacy); got != "" {
			t.Fatalf("MatchVideoResolution(%q) = %q, want empty", legacy, got)
		}
	}
}
