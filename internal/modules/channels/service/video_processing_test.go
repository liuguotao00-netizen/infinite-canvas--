package service

import (
	"strings"
	"testing"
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
	if err := ApplyVideoProcessingAdmission(input, config, profile); err != nil {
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
	if err := ApplyVideoProcessingAdmission(input, config, profile); err == nil || !strings.Contains(err.Error(), "帧率") {
		t.Fatalf("missing fps must be rejected, err=%v", err)
	}
}

func TestApplyVideoProcessingAdmissionDepthClearsProcessingOptions(t *testing.T) {
	input, config, profile := videoProcessingTestInput(VideoProcessingOperationDepth)
	input["metadata"] = map[string]any{"providerOptions": map[string]any{"volcengine-mediakit-enhance-video": map[string]any{"fps": float64(60)}}}
	config["interfaceType"] = "volcengine-mediakit-video-depth"
	config["fpsBand"] = "le60"
	if err := ApplyVideoProcessingAdmission(input, config, profile); err != nil {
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
	if err := ApplyVideoProcessingAdmission(input, config, profile); err == nil {
		t.Fatal("empty source accepted")
	}
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["referenceVideos"] = []any{map[string]any{"durationMs": 10_000, "width": 2560, "height": 1440}}
	if err := ApplyVideoProcessingAdmission(input, config, profile); err == nil {
		t.Fatal("unsupported source size accepted")
	}
	input, config, profile = videoProcessingTestInput(VideoProcessingOperationEnhance)
	input["referenceVideos"] = []any{map[string]any{"durationMs": 10_000}}
	input["referenceImages"] = []any{map[string]any{"url": "https://cdn.example/a.png"}}
	if err := ApplyVideoProcessingAdmission(input, config, profile); err == nil {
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
