package service

import (
	"encoding/json"
	"strings"
	"testing"

	"mfncanvas/internal/generation"
)

func TestNormalizeCapabilityConfigForSaveVideoAndImageDefaults(t *testing.T) {
	videoRaw, err := json.Marshal(generation.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3"))
	if err != nil {
		t.Fatal(err)
	}
	videoOut, err := normalizeCapabilityConfigForSave("video", "gemini-veo", "veo-3", videoRaw)
	if err != nil {
		t.Fatal(err)
	}
	video, err := generation.DecodeModelCapabilityConfig(videoOut)
	if err != nil || video == nil || video.Video == nil || video.Video.Duration.Default != 6 {
		t.Fatalf("video normalize = %#v err=%v", video, err)
	}

	imageRaw, err := json.Marshal(generation.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2"))
	if err != nil {
		t.Fatal(err)
	}
	imageOut, err := normalizeCapabilityConfigForSave("image", "openai-image", "gpt-image-2", imageRaw)
	if err != nil {
		t.Fatal(err)
	}
	image, err := generation.DecodeModelCapabilityConfig(imageOut)
	if err != nil || image == nil || image.Image == nil || len(image.Image.Size.Presets) == 0 {
		t.Fatalf("image normalize = %#v err=%v", image, err)
	}

	textRaw, err := json.Marshal(generation.DefaultModelCapabilityConfigForProtocol("openai-chat", "text", "gpt-5"))
	if err != nil {
		t.Fatal(err)
	}
	var textMap map[string]any
	if err := json.Unmarshal(textRaw, &textMap); err != nil {
		t.Fatal(err)
	}
	text := textMap["text"].(map[string]any)
	text["thinking"] = map[string]any{"preset": "openai-gpt5"}
	textRaw, _ = json.Marshal(textMap)
	textOut, err := normalizeCapabilityConfigForSave("text", "openai-chat", "gpt-5", textRaw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(textOut), `"mode":"levels"`) || !strings.Contains(string(textOut), `"effort-none"`) {
		t.Fatalf("thinking preset was not expanded: %s", textOut)
	}
}

func TestNormalizeCapabilityConfigRejectsIncompleteVideo(t *testing.T) {
	_, err := normalizeCapabilityConfigForSave("video", "gemini-veo", "veo-3", []byte(`{"version":1,"video":{"references":{"promptMaxChars":100}}}`))
	if err == nil {
		t.Fatal("expected incomplete video capability to be rejected")
	}
}

func TestNormalizeVideoCapabilityOnSaveHealsEmptyDurationSelection(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"version": 1,
		"video": map[string]any{
			"references":        map[string]any{"promptMaxChars": 8000, "maxImages": 1},
			"duration":          map[string]any{"selection": "", "values": []int{5, 10}, "default": 5, "min": 1, "max": 10},
			"ratios":            []string{"16:9"},
			"defaultRatio":      "16:9",
			"resolutions":       []string{"720p"},
			"defaultResolution": "720p",
			"generateAudio":     map[string]any{"supported": false, "default": false},
			"watermark":         map[string]any{"supported": false, "default": false},
			"operations":        []string{"text_to_video", "image_to_video"},
			"defaultOperation":  "text_to_video",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := normalizeCapabilityConfigForSave("video", "openai-videos", "demo", raw)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := generation.DecodeModelCapabilityConfig(out)
	if err != nil || profile == nil || profile.Video == nil {
		t.Fatalf("decode %#v err=%v", profile, err)
	}
	if profile.Video.Duration.Selection != "enum" || len(profile.Video.Duration.Values) != 2 || len(profile.Video.Duration.Values) == 0 {
		t.Fatalf("duration=%#v", profile.Video.Duration)
	}
	if profile.Video.Duration.Min != 0 || profile.Video.Duration.Max != 0 {
		t.Fatalf("enum duration should clear range fields: %#v", profile.Video.Duration)
	}
}

func TestPriceTierSelectorOverlap(t *testing.T) {
	err := validatePriceTierSelectorOverlap([]map[string]any{
		{"vquality": "720p", "operation": "text_to_video"},
		{"operation": "text_to_video", "vquality": "720p"},
	})
	if err == nil {
		t.Fatal("expected overlapping price tiers to be rejected")
	}
}

func TestNormalizePriceTierSelectorRejectsUnknownVideoKey(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{
		"version": 1,
		"video": map[string]any{
			"references":        map[string]any{"promptMaxChars": 100},
			"duration":          map[string]any{"selection": "enum", "values": []int{5}, "default": 5},
			"ratios":            []string{"16:9"},
			"defaultRatio":      "16:9",
			"resolutions":       []string{"720p"},
			"defaultResolution": "720p",
			"operations":        []string{"text_to_video"},
			"defaultOperation":  "text_to_video",
			"generateAudio":     map[string]any{"supported": false},
			"watermark":         map[string]any{"supported": false},
		},
	})
	_, _, err := normalizePriceTierSelectorJSON("video", raw, `{"resoluton":"720p"}`)
	if err == nil {
		t.Fatal("expected unknown selector key to be rejected")
	}
}
