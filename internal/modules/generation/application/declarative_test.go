package application

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
)

type fakeDeclarativeAdapter struct {
	baseURL string
}

func (a fakeDeclarativeAdapter) Metadata() protocol.Metadata {
	return protocol.Metadata{
		ID: "fake-image", Version: "1.0.0", Name: "Fake", Enabled: true, Execution: "declarative",
		Categories: []protocol.Capability{protocol.CapabilityImage},
		Scopes:     []protocol.Surface{protocol.SurfaceAdminSystemChannel, protocol.SurfaceCanvas},
		Create:     "/create", Poll: "/poll", Cancel: "/cancel",
		DetachedPolling: true,
	}
}

func (a fakeDeclarativeAdapter) BuildCreate(_ context.Context, req protocol.RequestContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: "POST", Path: "/create", ContentType: "application/json", Body: map[string]any{"prompt": req.Request.Prompt}}, nil
}

func (a fakeDeclarativeAdapter) ParseCreate(_ context.Context, _ []byte) (protocol.CreateResult, error) {
	return protocol.CreateResult{TaskID: "up-1", Status: protocol.StatusPending, Stage: "排队中"}, nil
}

func (a fakeDeclarativeAdapter) BuildPoll(_ context.Context, poll protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: "GET", Path: "/poll/" + poll.TaskID}, nil
}

func (a fakeDeclarativeAdapter) ParsePoll(_ context.Context, _ protocol.PollContext, _ []byte) (protocol.PollResult, error) {
	return protocol.PollResult{
		TaskID: "up-1", Status: protocol.StatusSucceeded,
		Result: &protocol.Result{Images: []protocol.MediaReference{{URL: a.baseURL + "/file.png", MIMEType: "image/png"}}},
	}, nil
}

func (a fakeDeclarativeAdapter) BuildCancel(_ context.Context, _ protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: "POST", Path: "/cancel"}, nil
}

func TestDeclarativeSubmitPollAndCancelWithFakeAdapter(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasPrefix(r.URL.Path, "/file"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 1, 2, 3})
		case strings.HasSuffix(r.URL.Path, "/poll/up-1"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"done":true}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"taskId":"up-1"}`))
		}
	}))
	defer server.Close()
	adapter := fakeDeclarativeAdapter{baseURL: server.URL}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	store := database.OpenTestDB(t)
	svc := New(store, Deps{
		Runtime: RuntimeDeps{
			Pool:             outbound.NewPool(),
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})
	ctx := channelsvc.WithProtocolRegistry(context.Background(), registry)
	input := channelsvc.Input{
		Mode:   "image",
		Prompt: "cat",
		Config: channelsvc.Config{BaseURL: server.URL, InterfaceType: "fake-image"},
	}
	out, err := svc.RunDeclarativeProtocolTask(store, ctx, input, adapter)
	if err != nil {
		t.Fatal(err)
	}
	items, _ := out["images"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("out=%+v", out)
	}
	item, _ := items[0].(map[string]interface{})
	if item == nil || !strings.HasPrefix(item["dataUrl"].(string), "data:image/png;base64,") {
		t.Fatalf("media item=%+v", item)
	}
	if len(requests) < 3 || requests[0] != "POST /v1/create" || requests[1] != "GET /v1/poll/up-1" || requests[2] != "GET /file.png" {
		t.Fatalf("requests=%v", requests)
	}

	// Submit 只返回上游任务标识；PollOnce 再完成下载。
	submitted, handled, err := svc.SubmitDeclarativeGenerationFromInput(store, ctx, "image", channelsdto.ChannelRuntime{}, "demo", input)
	if err != nil || !handled {
		t.Fatalf("submitted=%+v handled=%v err=%v", submitted, handled, err)
	}
	if submitted["taskId"] != "up-1" {
		t.Fatalf("submitted=%+v", submitted)
	}
	polled, handled, err := svc.PollDeclarativeGenerationFromInput(store, ctx, "image", channelsdto.ChannelRuntime{}, "demo", input, "up-1")
	if err != nil || !handled {
		t.Fatalf("polled=%+v handled=%v err=%v", polled, handled, err)
	}
	if items, _ := polled["images"].([]interface{}); len(items) != 1 {
		t.Fatalf("polled=%+v", polled)
	}

	// 取消协议执行请求。
	if err := svc.cancelDeclarativeProviderTask(ctx, input, adapter, "up-1"); err != nil {
		t.Fatal(err)
	}
	foundCancel := false
	for _, req := range requests {
		if req == "POST /v1/cancel" {
			foundCancel = true
		}
	}
	if !foundCancel {
		t.Fatalf("requests missing cancel: %v", requests)
	}
}

func TestDeclarativeMediaResultPreparesCheckpoint(t *testing.T) {
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "test-declarative-checkpoint-secret"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })
	store := database.OpenTestDB(t)
	adapter := fakeDeclarativeAdapter{}
	registry, _ := protocol.NewRegistry(adapter)
	svc := New(store, Deps{
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})
	input := channelsvc.Input{Mode: "image", Config: channelsvc.Config{BaseURL: "https://api.example.com", InterfaceType: "fake-image"}}
	// finishDeclarativeMediaResult 在没有真实下载任务上下文时返回 NotReady 的条件外，下载失败必须显式报错；
	// 这里通过构造一个不可达 URL 验证媒体下载错误不会伪造成素材。
	_, err := svc.finishDeclarativeProtocolResult(store, context.Background(), input, "image", &protocol.Result{
		Images: []protocol.MediaReference{{URL: "https://127.0.0.1:1/unreachable.png"}},
	})
	if err == nil {
		t.Fatal("expected download failure")
	}
}
