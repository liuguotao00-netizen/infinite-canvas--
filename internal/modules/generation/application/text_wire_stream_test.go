package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	channelsservice "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeclarativeTextStreamEmitsDeltaBeforeEnd(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	deltaReceived := make(chan struct{}, 1)
	var deltas strings.Builder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Errorf("decode body: %v", err)
			return
		}
		if payload["stream"] != true {
			t.Errorf("stream = %#v", payload["stream"])
		}
		options, _ := payload["stream_options"].(map[string]any)
		if options["include_usage"] != true {
			t.Errorf("stream_options = %#v", payload["stream_options"])
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-deltaReceived:
		case <-time.After(3 * time.Second):
			t.Error("text was buffered until the response ended")
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	adapter := loadTextStreamAdapter(t, "/v1/chat/completions")
	input := channelsservice.Input{
		Mode:       "text",
		Prompt:     "hello",
		StreamText: true,
		OnTextDelta: func(delta string) {
			deltas.WriteString(delta)
			select {
			case deltaReceived <- struct{}{}:
			default:
			}
		},
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "test-model", InterfaceType: "test-text-stream"},
	}
	out, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
	if err != nil {
		t.Fatalf("svc.RunDeclarativeProtocolTask: %v", err)
	}
	if out["text"] != "hello" || deltas.String() != "hello" {
		t.Fatalf("out=%#v deltas=%q", out, deltas.String())
	}
	usage, _ := out["usage"].(map[string]any)
	if usage["prompt_tokens"] != float64(3) || usage["completion_tokens"] != float64(1) {
		t.Fatalf("usage=%#v", out["usage"])
	}
}

func TestDeclarativeTextStreamResponsesAndClaude(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	cases := []struct {
		path  string
		event string
	}{
		{"/v1/responses", "event: response.output_text.delta\ndata: {\"delta\":\"hello\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{}}\n\n"},
		{"/v1/messages", "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			var deltas strings.Builder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("path = %q", r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.event)
			}))
			defer server.Close()
			adapter := loadTextStreamAdapter(t, tc.path)
			input := channelsservice.Input{
				Mode: "text", Prompt: "hello", StreamText: true,
				OnTextDelta: func(delta string) { deltas.WriteString(delta) },
				Config:      channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"},
			}
			out, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
			if err != nil || out["text"] != "hello" || deltas.String() != "hello" {
				t.Fatalf("out=%#v deltas=%q err=%v", out, deltas.String(), err)
			}
		})
	}
}

func TestDeclarativeTextStreamFallsBackToJSON(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hello"}}]}`)
	}))
	defer server.Close()

	adapter := loadTextStreamAdapter(t, "/v1/chat/completions")
	input := channelsservice.Input{
		Mode:       "text",
		Prompt:     "hello",
		StreamText: true,
		Config:     channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"},
	}
	out, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
	if err != nil {
		t.Fatalf("svc.RunDeclarativeProtocolTask: %v", err)
	}
	if out["text"] != "hello" {
		t.Fatalf("out=%#v", out)
	}
}

func TestDeclarativeTextStreamDegradesToNonStreamOnRejection(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)
	setTestPrivateUpstreams(t)

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		if payload["stream"] == true {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"streaming is not supported for this model"}}`)
			return
		}
		if _, hasStreamOptions := payload["stream_options"]; hasStreamOptions {
			t.Errorf("non-stream fallback must not carry stream_options: %#v", payload)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"fallback-ok"}}]}`)
	}))
	defer server.Close()

	adapter := loadTextStreamAdapter(t, "/v1/chat/completions")
	input := channelsservice.Input{
		Mode:       "text",
		Prompt:     "hello",
		StreamText: true,
		Config:     channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"},
	}
	out, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
	if err != nil {
		t.Fatalf("RunDeclarativeProtocolTask: %v", err)
	}
	if out["text"] != "fallback-ok" {
		t.Fatalf("out=%#v, want fallback-ok", out)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 (stream rejected -> non-stream fallback)", calls)
	}
}

func TestDeclarativeTextStreamDoesNotDegradeOn404ModelNotFound(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)
	setTestPrivateUpstreams(t)

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":{"message":"404 model not found for stream endpoint"}}`)
	}))
	defer server.Close()

	adapter := loadTextStreamAdapter(t, "/v1/chat/completions")
	input := channelsservice.Input{
		Mode:       "text",
		Prompt:     "hello",
		StreamText: true,
		Config:     channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "missing-model"},
	}
	_, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
	if err == nil {
		t.Fatal("expected 404 error, got nil")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (404 model not found must not trigger non-stream fallback)", calls)
	}
}

func TestCanvasTextAgentStreamDegradesOnlyBeforeFirstByte(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)
	setTestPrivateUpstreams(t)

	agentAdapter := loadTextAgentStreamAdapter(t)

	t.Run("degrades when rejected before first byte", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			body, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			if payload["stream"] == true {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":{"message":"stream mode is not supported"}}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"agent-fallback-ok"}}]}`)
		}))
		defer server.Close()

		input := channelsservice.Input{
			Mode:       "text",
			StreamText: true,
			Messages:   []channelsservice.TextMessage{{Role: "user", Content: "hi"}},
			Tools:      []map[string]any{{"type": "function", "function": map[string]any{"name": "noop"}}},
			Config:     channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"},
		}
		out, _, err := svc.runCanvasTextAgent(store, context.Background(), input, agentAdapter)
		if err != nil {
			t.Fatalf("runCanvasTextAgent: %v", err)
		}
		if out["text"] != "agent-fallback-ok" {
			t.Fatalf("out=%#v, want agent-fallback-ok", out)
		}
		if calls != 2 {
			t.Fatalf("calls = %d, want 2", calls)
		}
	})

	t.Run("does not degrade after emitting delta", func(t *testing.T) {
		calls := 0
		var emitted strings.Builder
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"error\":{\"message\":\"400 stream aborted mid-flight\"}}\n\n")
		}))
		defer server.Close()

		input := channelsservice.Input{
			Mode:        "text",
			StreamText:  true,
			Messages:    []channelsservice.TextMessage{{Role: "user", Content: "hi"}},
			Tools:       []map[string]any{{"type": "function", "function": map[string]any{"name": "noop"}}},
			OnTextDelta: func(delta string) { emitted.WriteString(delta) },
			Config:      channelsservice.Config{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"},
		}
		_, _, err := svc.runCanvasTextAgent(store, context.Background(), input, agentAdapter)
		if err == nil {
			t.Fatal("expected stream error after partial delta, got nil")
		}
		if emitted.String() != "partial" {
			t.Fatalf("emitted = %q, want partial", emitted.String())
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1 (must not re-run non-stream after delta emitted)", calls)
		}
	})
}

func loadTextAgentStreamAdapter(t *testing.T) protocol.AgentAdapter {
	t.Helper()
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-agent-stream","version":"1.0.0","name":"TestAgent","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-agent-stream","label":"TestAgent","capabilities":["text"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/v1/chat/completions","body":{"model":{"$ref":"request.model"}}},
			"agent":{"method":"POST","path":"/v1/chat/completions","body":{"model":{"$ref":"request.model"},"messages":{"$ref":"request.chatCompletion.messages"}}},
			"response":{"textPaths":["choices.0.message.content"],"resultKind":"text"},
			"agentResponse":{"textPaths":["choices.0.message.content"]}}]}
	}`)
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	agent, ok := adapter.(protocol.AgentAdapter)
	if !ok {
		t.Fatal("adapter does not implement protocol.AgentAdapter")
	}
	return agent
}

func loadTextStreamAdapter(t *testing.T, path string) protocol.Adapter {
	t.Helper()
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-text-stream","version":"1.0.0","name":"Test","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-text-stream","label":"Test","capabilities":["text"],"scopes":["canvas"],
			"create":{"method":"POST","path":"` + path + `","body":{"model":{"$ref":"request.model"}}},
			"response":{"textPaths":["choices.0.message.content"],"resultKind":"text"}}]}
	}`)
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}
