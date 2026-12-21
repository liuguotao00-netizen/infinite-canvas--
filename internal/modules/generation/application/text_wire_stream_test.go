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
