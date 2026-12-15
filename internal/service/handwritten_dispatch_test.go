package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
)

func TestSubmitHandwrittenGenerationOfficialVideoFailClosed(t *testing.T) {
	for _, protocolID := range []string{
		string(model.ChannelInterfaceGeminiVeo),
		string(model.ChannelInterfaceVolcengineArkVideo),
		string(model.ChannelInterfaceVolcengineArkSeedance25),
		string(model.ChannelInterfaceXAIVideo),
		string(model.ChannelInterfaceNewAPIVideo),
		string(model.ChannelInterfaceVolcengineJiMengVideo),
	} {
		t.Run(protocolID, func(t *testing.T) {
			_, err := submitHandwrittenGeneration(context.Background(), "video", generation.Input{
				Mode: "video",
				Config: generation.Config{
					InterfaceType: protocolID,
					Model:         "doubao-seedance-1-0-pro",
					BaseURL:       "https://ark.example.com/api/v3",
				},
			})
			if err == nil || !strings.Contains(err.Error(), "视频插件未安装") {
				t.Fatalf("official video %s = %v", protocolID, err)
			}
		})
	}
}

func TestSubmitHandwrittenGenerationMiniMaxAudioFailClosed(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		t.Errorf("plugin audio must not call upstream: %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()
	protocols := []string{
		string(model.ChannelInterfaceMiniMaxSpeech),
		string(model.ChannelInterfaceEvoLinkSeedAudio),
		string(model.ChannelInterfaceEvoLinkQwenAudioTTS),
		string(model.ChannelInterfaceDoubaoStreamingTTS),
		"custom-audio",
		"",
	}
	for _, protocolID := range protocols {
		t.Run(firstNonEmpty(protocolID, "empty"), func(t *testing.T) {
			_, err := submitHandwrittenGeneration(context.Background(), "audio", generation.Input{
				Mode:   "audio",
				Prompt: "你好",
				Config: generation.Config{
					InterfaceType: protocolID,
					Model:         "speech-01",
					BaseURL:       server.URL,
					APIKey:        "test-key",
				},
			})
			if err == nil || !strings.Contains(err.Error(), "不支持手写回退") {
				t.Fatalf("got %v", err)
			}
			if protocolID != "" && !strings.Contains(err.Error(), protocolID) {
				t.Fatalf("error missing protocol id: %v", err)
			}
		})
	}
	if hits != 0 {
		t.Fatalf("upstream hits=%d", hits)
	}
}

func TestSubmitHandwrittenGenerationOpenAIImageRejectsMaskWithoutSource(t *testing.T) {
	mask := generation.Media{DataURL: "data:image/png;base64,aaaa"}
	_, err := submitHandwrittenGeneration(context.Background(), "image", generation.Input{
		Mode: "image",
		Config: generation.Config{
			InterfaceType: string(model.ChannelInterfaceOpenAIImage),
			Model:         "gpt-image-1",
			BaseURL:       "https://api.openai.com",
			APIKey:        "test",
		},
		Mask: &mask,
	})
	if err == nil {
		t.Fatal("expected mask validation error")
	}
	if !strings.Contains(err.Error(), "蒙版") {
		t.Fatalf("got %v", err)
	}
}

const handwrittenTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestOpenAIImageGenerationsOmitsDirtyKeys(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"`+handwrittenTestPNG+`"}]}`)
	}))
	defer server.Close()
	result, err := submitHandwrittenGeneration(context.Background(), "image", generation.Input{
		Mode:   "image",
		Prompt: "a cup",
		Config: generation.Config{
			InterfaceType:         string(model.ChannelInterfaceOpenAIImage),
			Model:                 "gpt-image-1",
			BaseURL:               server.URL,
			APIKey:                "test-key",
			Size:                  "auto",
			Quality:               "auto",
			ImageResolution:       "2k",
			TransparentBackground: "false",
		},
		ImageCapability: &generation.ImageCapabilityConfig{
			Quality:               generation.ImageQualityConfig{Supported: true},
			ResponseFormat:        generation.ParameterSupport{Supported: false},
			OutputFormat:          generation.ParameterSupport{Supported: false},
			Size:                  generation.ImageSizeConfig{Parameter: "size"},
			TransparentBackground: generation.VideoBooleanConfig{Supported: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	urls, _, _, err := imageURLsFromDeclarativeResult(result)
	if err != nil || len(urls) != 1 || !strings.HasPrefix(urls[0], "data:image/png;base64,") {
		t.Fatalf("urls=%v err=%v", urls, err)
	}
	for _, key := range []string{"quality", "size", "response_format", "output_format", "resolution", "imageResolution", "background", "image", "mask"} {
		if _, ok := body[key]; ok {
			t.Fatalf("dirty key %s in %#v", key, body)
		}
	}
	if body["model"] != "gpt-image-1" || body["prompt"] != "a cup" || body["n"] != float64(1) {
		t.Fatalf("body=%#v", body)
	}
}

func TestHandwrittenImageDispatchRoutes(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	pngBody := `{"data":[{"b64_json":"` + handwrittenTestPNG + `"}]}`
	cases := []struct {
		name      string
		iface     model.ChannelInterfaceType
		modelName string
		wantPath  string
	}{
		{name: "grok", iface: model.ChannelInterfaceGrokImage, modelName: "grok-2-image", wantPath: "/v1/images/generations"},
		{name: "ark", iface: model.ChannelInterfaceVolcengineArkImage, modelName: "doubao-seedream-4-0", wantPath: "/v1/images/generations"},
		{name: "gemini", iface: model.ChannelInterfaceGeminiImage, modelName: "gemini-2.5-flash-image", wantPath: "/v1beta/models/gemini-2.5-flash-image:generateContent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				if tc.iface == model.ChannelInterfaceGeminiImage {
					_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"`+handwrittenTestPNG+`"}}]}}]}`)
					return
				}
				_, _ = io.WriteString(w, pngBody)
			}))
			defer server.Close()
			result, err := submitHandwrittenGeneration(context.Background(), "image", generation.Input{
				Mode:   "image",
				Prompt: "a cup",
				Config: generation.Config{
					InterfaceType: string(tc.iface),
					Model:         tc.modelName,
					BaseURL:       server.URL,
					APIKey:        "test-key",
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if gotPath != tc.wantPath {
				t.Fatalf("path=%s want %s", gotPath, tc.wantPath)
			}
			if _, _, _, err := imageURLsFromDeclarativeResult(result); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("jimeng", func(t *testing.T) {
		var actions []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actions = append(actions, r.URL.Query().Get("Action"))
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("Action") {
			case jiMengSubmitAction:
				_, _ = io.WriteString(w, `{"code":10000,"message":"Success","data":{"task_id":"jm-1"}}`)
			case jiMengResultAction:
				_, _ = io.WriteString(w, `{"code":10000,"message":"Success","data":{"status":"done","binary_data_base64":["`+handwrittenTestPNG+`"]}}`)
			default:
				http.Error(w, "unknown action", http.StatusBadRequest)
			}
		}))
		defer server.Close()
		result, err := submitHandwrittenGeneration(context.Background(), "image", generation.Input{
			Mode:   "image",
			Prompt: "a cup",
			Config: generation.Config{
				InterfaceType: string(model.ChannelInterfaceVolcengineJiMengImage),
				Model:         "jimeng-image",
				BaseURL:       server.URL,
				APIKey:        "ak",
				SecretKey:     "sk",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(actions) < 2 || actions[0] != jiMengSubmitAction || actions[1] != jiMengResultAction {
			t.Fatalf("actions=%v", actions)
		}
		if _, _, _, err := imageURLsFromDeclarativeResult(result); err != nil {
			t.Fatal(err)
		}
	})
}

func TestHandwrittenGrokVideoSubmitDefersPoll(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			posts++
			_, _ = io.WriteString(w, `{"id":"vid-1"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"processing"}`)
	}))
	defer server.Close()
	input := generation.Input{
		Mode:   "video",
		Prompt: "a street",
		Config: generation.Config{
			InterfaceType: "custom-video",
			Model:         "grok-video",
			BaseURL:       server.URL,
			APIKey:        "test-key",
		},
	}
	_, err := submitHandwrittenGeneration(context.Background(), "video", input)
	var pending ProviderStatePendingError
	if !errors.As(err, &pending) || pending.TaskID != "vid-1" {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
	_, err = submitHandwrittenGeneration(withHandwrittenResumeID(context.Background(), "vid-1"), "video", input)
	if !errors.As(err, &pending) || posts != 1 {
		t.Fatalf("resume posts=%d err=%v", posts, err)
	}
}
