package service

import (
	"errors"
	"strings"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

func videoProcessingTestInput(operation string) (map[string]any, map[string]any, *ModelCapabilityConfig) {
	input := map[string]any{
		"referenceVideos": []any{map[string]any{
			"storageKey": "resource:video-1",
			"url":        "https://cdn.example/source.mp4",
			"durationMs": 10_000,
			"width":      1280,
			"height":     720,
		}},
		"metadata": map[string]any{
			"providerOptions": map[string]any{
				"volcengine-mediakit-enhance-video": map[string]any{
					"fps":           float64(60),
					"bitrate_level": "HIGH",
					"unknown":       "drop-me",
				},
				"other-protocol": map[string]any{"fps": float64(30)},
			},
		},
	}
	config := map[string]any{"interfaceType": "volcengine-mediakit-enhance-video", "vquality": "1080p"}
	profile := &ModelCapabilityConfig{Video: &VideoCapabilityConfig{
		DefaultOperation: VideoProcessingOperationEnhance,
		Resolutions:      []string{"720p", "1080p"},
		Processing: &VideoProcessingConfig{
			FPSPolicy:        VideoProcessingFPSUserSelect,
			FPSOptions:       []int{30, 60, 120},
			MaxSourceSeconds: 180,
		},
	}}
	if operation == VideoProcessingOperationDepth {
		profile.Video.DefaultOperation = VideoProcessingOperationDepth
		profile.Video.Processing = &VideoProcessingConfig{MaxSourceSeconds: 600}
	}
	return input, config, profile
}

func TestApplyVideoProcessingAdmissionReadsNamespacedOptions(t *testing.T) {
	input, config, profile := videoProcessingTestInput(VideoProcessingOperationEnhance)
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err != nil {
		t.Fatalf("admission rejected valid processing options: %v", err)
	}
	metadata := input["metadata"].(map[string]any)
	if metadata["videoEditOperation"] != VideoProcessingOperationEnhance || metadata[videoProcessingMetadataKey] != true {
		t.Fatalf("metadata = %#v", metadata)
	}
	namespaced, ok := metadata["providerOptions"].(map[string]any)
	if !ok || len(namespaced) != 1 {
		t.Fatalf("providerOptions must keep only active protocol: %#v", metadata["providerOptions"])
	}
	options, _ := namespaced["volcengine-mediakit-enhance-video"].(map[string]any)
	if options["fps"] != 60 || options["bitrate_level"] != "high" {
		t.Fatalf("options = %#v", options)
	}
	if _, exists := options["unknown"]; exists {
		t.Fatalf("unknown option leaked: %#v", options)
	}
	if config["fpsBand"] != "le60" || config["videoSeconds"] != "10" {
		t.Fatalf("config = %#v", config)
	}
	if _, exists := config["size"]; exists {
		t.Fatalf("processing must strip size: %#v", config)
	}
}

func TestApplyVideoProcessingAdmissionRequiresAllowedFPS(t *testing.T) {
	input, config, profile := videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["metadata"] = map[string]any{}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err == nil || !strings.Contains(err.Error(), "帧率") {
		t.Fatalf("missing fps must be rejected, err=%v", err)
	}
}

func TestApplyVideoProcessingAdmissionDepthClearsProcessingOptions(t *testing.T) {
	input, config, profile := videoProcessingTestInput(VideoProcessingOperationDepth)
	input["metadata"] = map[string]any{"providerOptions": map[string]any{"volcengine-mediakit-enhance-video": map[string]any{"fps": float64(60)}}}
	config["interfaceType"] = "volcengine-mediakit-video-depth"
	config["fpsBand"] = "le60"
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err != nil {
		t.Fatalf("depth admission failed: %v", err)
	}
	metadata := input["metadata"].(map[string]any)
	namespaced, _ := metadata["providerOptions"].(map[string]any)
	if options, _ := namespaced["volcengine-mediakit-video-depth"].(map[string]any); options == nil || len(options) != 0 {
		t.Fatalf("depth options must be empty: %#v", namespaced)
	}
	if _, exists := config["vquality"]; exists {
		t.Fatalf("depth must clear vquality: %#v", config)
	}
	if _, exists := config["fpsBand"]; exists {
		t.Fatalf("depth must clear fpsBand: %#v", config)
	}
	if metadata["videoEditOperation"] != VideoProcessingOperationDepth {
		t.Fatalf("metadata = %#v", metadata)
	}
}

func TestApplyVideoProcessingAdmissionRejectsInvalidSource(t *testing.T) {
	input, config, profile := videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["referenceVideos"] = []any{}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err == nil {
		t.Fatal("empty source accepted")
	}
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["referenceVideos"] = []any{map[string]any{"durationMs": 10_000, "width": 2560, "height": 1440}}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err == nil {
		t.Fatal("unsupported source size accepted")
	}
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["referenceVideos"] = []any{map[string]any{"durationMs": 10_000}}
	input["referenceImages"] = []any{map[string]any{"url": "https://cdn.example/a.png"}}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err == nil {
		t.Fatal("processing with reference image accepted")
	}
}

func TestValidateVideoProcessingTaskUsesEditOperation(t *testing.T) {
	profile := &VideoCapabilityConfig{
		DefaultOperation: VideoProcessingOperationEnhance,
		Operations:       []string{VideoProcessingOperationEnhance},
		Resolutions:      []string{"720p", "1080p"},
		References:       VideoReferenceConfig{MaxVideos: 1},
		DurationSupported: func() *bool {
			value := false
			return &value
		}(),
		Processing: &VideoProcessingConfig{FPSPolicy: VideoProcessingFPSKeepSource},
	}
	input := Input{
		Mode:      "video",
		Operation: VideoProcessingOperationEnhance,
		Config:    Config{VQuality: "1080p", VideoSeconds: "10"},
		ReferenceVideos: []Media{{
			StorageKey: "resource:video-1",
			URL:        "https://cdn.example/source.mp4",
			DurationMs: 10_000,
		}},
		Metadata: map[string]any{"videoEditOperation": VideoProcessingOperationEnhance},
	}
	if err := ValidateVideoTask(profile, &input); err != nil {
		t.Fatalf("enhance task rejected: %v", err)
	}
	input.Metadata = map[string]any{"videoEditOperation": VideoProcessingOperationDepth}
	if err := ValidateVideoTask(profile, &input); err == nil {
		t.Fatal("operation outside capability operations must be rejected")
	}
}

func TestApplyVideoProcessingAdmissionRejectsLegacyDurationMsAndFPSBandBypass(t *testing.T) {
	// 1. 清理旧键 duration_ms 回退：只传 duration_ms 不传 durationMs 必须被拒。
	input, config, profile := videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["referenceVideos"] = []any{map[string]any{
		"storageKey":  "resource:video-legacy",
		"duration_ms": 10_000,
		"width":       1280,
		"height":      720,
	}}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute); err == nil {
		t.Fatal("legacy duration_ms without durationMs must be rejected")
	}

	// 2. 报价估算态 fpsBand 路径不得跳过 bitrate_level / bitrate 校验与未知键白名单清洗。
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["metadata"] = map[string]any{
		"providerOptions": map[string]any{
			"volcengine-mediakit-enhance-video": map[string]any{
				"fpsBand":       "le60",
				"bitrate_level": "ultra",
			},
		},
	}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote); err == nil {
		t.Fatal("invalid bitrate_level must not bypass validation via fpsBand")
	}

	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["metadata"] = map[string]any{
		"providerOptions": map[string]any{
			"volcengine-mediakit-enhance-video": map[string]any{
				"fpsBand": "le60",
				"bitrate": 999_999,
			},
		},
	}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote); err == nil {
		t.Fatal("out-of-range bitrate must not bypass validation via fpsBand")
	}

	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["metadata"] = map[string]any{
		"providerOptions": map[string]any{
			"volcengine-mediakit-enhance-video": map[string]any{
				"fps":     999,
				"fpsBand": "le60",
			},
		},
	}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote); err == nil {
		t.Fatal("invalid explicit fps must not fallback to fpsBand")
	}

	// 3. 合法 fpsBand（仅报价估算态）必须照常校验并归一化 bitrate_level，同时剔除未知键与 fpsBand，且二次幂等调用也通过。
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["metadata"] = map[string]any{
		"providerOptions": map[string]any{
			"volcengine-mediakit-enhance-video": map[string]any{
				"fpsBand":       "le60",
				"bitrate_level": "MEDIUM",
				"injected":      "must-be-dropped",
			},
		},
	}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote); err != nil {
		t.Fatalf("valid fpsBand in quote mode failed: %v", err)
	}
	if config["fpsBand"] != "le60" {
		t.Fatalf("config[fpsBand] = %#v, want le60", config["fpsBand"])
	}
	opts := input["metadata"].(map[string]any)["providerOptions"].(map[string]any)["volcengine-mediakit-enhance-video"].(map[string]any)
	if opts["bitrate_level"] != "medium" {
		t.Fatalf("bitrate_level not normalized: %#v", opts)
	}
	if _, exists := opts["injected"]; exists {
		t.Fatalf("unknown key leaked via fpsBand path: %#v", opts)
	}
	if _, exists := opts["fpsBand"]; exists {
		t.Fatalf("fpsBand must be stripped from upstream providerOptions: %#v", opts)
	}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote); err != nil {
		t.Fatalf("second idempotent quote admission failed: %v", err)
	}

	// 4. B-P1-6：后台仅允许 [24, 30] 时，即使报价估算态传 fpsBand="le120" / "le60" 也必返 400。
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	profile.Video.Processing.FPSOptions = []int{24, 30}
	for _, disallowedBand := range []string{"le60", "le120"} {
		input["metadata"] = map[string]any{
			"providerOptions": map[string]any{
				"volcengine-mediakit-enhance-video": map[string]any{"fpsBand": disallowedBand},
			},
		}
		delete(config, "fpsBand")
		err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("fpsBand=%q outside FPSOptions=[24,30] must return 400, got %v", disallowedBand, err)
		}
	}

	// 5. 后台允许 [24, 30] 时，报价估算态传合法 fpsBand="le30" 正常通过。
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	profile.Video.Processing.FPSOptions = []int{24, 30}
	input["metadata"] = map[string]any{
		"providerOptions": map[string]any{
			"volcengine-mediakit-enhance-video": map[string]any{"fpsBand": "le30"},
		},
	}
	if err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionQuote); err != nil {
		t.Fatalf("valid fpsBand=le30 for FPSOptions=[24,30] in quote mode failed: %v", err)
	}
	if config["fpsBand"] != "le30" {
		t.Fatalf("config[fpsBand] = %#v, want le30", config["fpsBand"])
	}

	// 6. 真实下单/切线态（Execute）：不传 fps 仅传 fpsBand="le30" 必返 400（无论在 providerOptions 还是 config 中）。
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	profile.Video.Processing.FPSOptions = []int{24, 30}
	config["fpsBand"] = "le30"
	input["metadata"] = map[string]any{
		"providerOptions": map[string]any{
			"volcengine-mediakit-enhance-video": map[string]any{"fpsBand": "le30"},
		},
	}
	err := ApplyVideoProcessingAdmission(input, config, profile, VideoProcessingAdmissionExecute)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("execute mode without explicit fps must return 400 even with valid fpsBand, got %v", err)
	}
}
