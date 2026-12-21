package application

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
)

func probeVideoManifest(t *testing.T) []byte {
	t.Helper()
	return []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-async-video","version":"1.0.0","name":"Test Video","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-async-video","label":"Test Video","capabilities":["video"],"scopes":["admin.system-channel"],
			"create":{"method":"POST","path":"/v1/video/create"},
			"poll":{"method":"GET","path":"/v1/video/tasks/{{taskId}}","intervalSeconds":5},
			"response":{"taskIdPaths":["data.task_id"],"statusPaths":["data.task_status"],"resultUrlPaths":["data.video_url"],"errorPaths":["data.error"],"resultKind":"video"}}]}
	}`)
}

func probeVideoService(t *testing.T, store *gorm.DB) Service {
	t.Helper()
	adapter, err := protocol.LoadManifest(probeVideoManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	svc := testService(t, store)
	svc.deps.Runtime.ProtocolRegistry = func() (*protocol.Registry, error) { return registry, nil }
	svc.deps.Channels.IsDeclarativeProtocol = func(protocolID string) (bool, error) {
		return protocolID == "test-async-video", nil
	}
	svc.deps.Channels.ChannelMediaTransport = func(*gorm.DB, string) (*channelssvc.ReferenceMediaTransport, error) {
		return &channelssvc.ReferenceMediaTransport{}, nil
	}
	return svc
}

func videoProbeInput(baseURL string) channelssvc.ChannelModelProbe {
	return channelssvc.ChannelModelProbe{
		Channel: channelsdto.ModelChannel{
			ID: "ch-video", Name: "Test Video Channel", APIFormat: "openai", BaseURL: baseURL, APIKey: "test-key", Enabled: true, Timeout: 30,
		},
		Capability: "video", Protocol: "test-async-video", ModelKey: "video-model", ProviderModelKey: "video-model",
	}
}

func TestRunChannelModelProbeVideoPollsUntilCompleted(t *testing.T) {
	store := openTestStore(t)
	svc := probeVideoService(t, store)
	setTestPrivateUpstreams(t)

	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/video/create":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"task_id": "vid-1", "task_status": "processing"}})
		case "/v1/video/tasks/vid-1":
			if polls.Add(1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"task_id": "vid-1", "task_status": "processing"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"task_id": "vid-1", "task_status": "completed", "video_url": "https://example.com/video.mp4"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := svc.RunChannelModelProbe(ctx, videoProbeInput(server.URL)); err != nil {
		t.Fatalf("video probe should wait for async completion: %v", err)
	}
	if polls.Load() < 2 {
		t.Fatalf("expected pending then completed poll, got %d polls", polls.Load())
	}
}

func TestRunChannelModelProbeVideoReportsUpstreamFailure(t *testing.T) {
	store := openTestStore(t)
	svc := probeVideoService(t, store)
	setTestPrivateUpstreams(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/video/create":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"task_id": "vid-fail", "task_status": "processing"}})
		case "/v1/video/tasks/vid-fail":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"task_id": "vid-fail", "task_status": "failed", "error": "upstream rejected video"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := svc.RunChannelModelProbe(ctx, videoProbeInput(server.URL))
	if err == nil || !(strings.Contains(err.Error(), "upstream rejected video") || strings.Contains(err.Error(), "上游任务失败")) {
		t.Fatalf("expected upstream video failure, got %v", err)
	}
}
