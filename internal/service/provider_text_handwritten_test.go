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

func TestRunPreparedDeclarativeTextHandwrittenChat(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	var gotModel string
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path=%s", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		gotModel, _ = body["model"].(string)
		if _, ok := body["stream"]; ok {
			t.Errorf("non-stream body set stream=%v", body["stream"])
		}
		messages, _ := body["messages"].([]any)
		if len(messages) != 2 {
			t.Errorf("messages=%v", messages)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"你好"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`)
	}))
	defer server.Close()

	out, err := runPreparedDeclarativeText(context.Background(), generation.Input{
		Mode:   "text",
		Prompt: "hi",
		Config: generation.Config{
			InterfaceType: string(model.ChannelInterfaceChatCompletion),
			Model:         "gpt-test",
			BaseURL:       server.URL,
			APIKey:        "test-key",
			SystemPrompt:  "be brief",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotModel != "gpt-test" || out["text"] != "你好" {
		t.Fatalf("calls=%d model=%s out=%#v", calls, gotModel, out)
	}
	usage, _ := out["usage"].(map[string]interface{})
	if usage["prompt_tokens"] != float64(2) {
		t.Fatalf("usage=%#v", out["usage"])
	}
}

func TestHandwrittenClaudeRejectsReferenceVideo(t *testing.T) {
	_, err := runHandwrittenTextTask(context.Background(), generation.Input{
		Mode:            "text",
		Prompt:          "看这段视频",
		ReferenceVideos: []generation.Media{{URL: "https://cdn.example.com/a.mp4"}},
		Config: generation.Config{
			InterfaceType: string(model.ChannelInterfaceClaudeAPI),
			Model:         "claude-test",
		},
	})
	if err == nil || !strings.Contains(err.Error(), "视频") {
		t.Fatalf("got %v", err)
	}
}

func TestAsyncAudioCreateDefersWithoutPoll(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	gets := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			gets++
		}
		if r.URL.Path != "/v1/audio/tasks" {
			t.Errorf("path=%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"aud-1","status":"processing"}`)
	}))
	defer server.Close()

	_, err := submitHandwrittenGeneration(context.Background(), "audio", generation.Input{
		Mode:   "audio",
		Prompt: "你好",
		Config: generation.Config{
			InterfaceType: string(model.ChannelInterfaceAsyncAudio),
			Model:         "tts-1",
			BaseURL:       server.URL,
			APIKey:        "test-key",
		},
	})
	var pending ProviderStatePendingError
	if !errors.As(err, &pending) || pending.TaskID != "aud-1" || gets != 0 {
		t.Fatalf("pending=%+v gets=%d err=%v", pending, gets, err)
	}

	gets = 0
	posts := 0
	resumeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
		}
		if r.Method == http.MethodGet {
			gets++
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"aud-1","status":"processing"}`)
	}))
	defer resumeServer.Close()
	_, err = submitHandwrittenGeneration(withHandwrittenResumeID(context.Background(), "aud-1"), "audio", generation.Input{
		Mode:   "audio",
		Prompt: "你好",
		Config: generation.Config{
			InterfaceType: string(model.ChannelInterfaceAsyncAudio),
			Model:         "tts-1",
			BaseURL:       resumeServer.URL,
			APIKey:        "test-key",
		},
	})
	if !errors.As(err, &pending) || pending.TaskID != "aud-1" || posts != 0 || gets != 1 {
		t.Fatalf("resume pending=%+v posts=%d gets=%d err=%v", pending, posts, gets, err)
	}
}
