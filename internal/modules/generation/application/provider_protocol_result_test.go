package application

import (
	generationsvc "mfncanvas/internal/modules/generation/service"

	"context"
	"encoding/json"
	"errors"
	channelsservice "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProtocolResultReadyAcceptsResultEndpoint(t *testing.T) {
	withResult, err := protocol.LoadManifest([]byte(resultEndpointManifest("image", true)))
	if err != nil {
		t.Fatal(err)
	}
	without, err := protocol.LoadManifest([]byte(resultEndpointManifest("image", false)))
	if err != nil {
		t.Fatal(err)
	}
	if !generationsvc.ProtocolResultReady("image", nil, withResult) {
		t.Fatal("result endpoint should make an empty image result ready")
	}
	if generationsvc.ProtocolResultReady("image", nil, without) {
		t.Fatal("image result without media or result endpoint is not ready")
	}
	if !generationsvc.ProtocolResultReady("text", nil, without) {
		t.Fatal("non-media mode is ready without an inline payload")
	}
	if !generationsvc.ProtocolResultReady("video", &protocol.Result{Videos: []protocol.MediaReference{{URL: "https://cdn.example/clip.mp4"}}}, without) {
		t.Fatal("inline media should be ready without a result endpoint")
	}
}

func TestRunDeclarativeProtocolTaskDownloadsBinaryResult(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var resultHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gen":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "job-1", "status": "succeeded"})
		case "/v1/jobs/job-1/content":
			resultHits++
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png-bytes"))
		default:
			t.Errorf("unexpected upstream request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter, err := protocol.LoadManifest([]byte(resultEndpointManifest("image", true)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.RunDeclarativeProtocolTask(store, context.Background(), channelsservice.Input{
		Mode:   "image",
		Prompt: "a cat",
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	}, adapter)
	if err != nil {
		t.Fatal(err)
	}
	if resultHits != 1 || out["mode"] != "image" {
		t.Fatalf("hits=%d out=%v", resultHits, out)
	}
	images, _ := out["images"].([]interface{})
	if len(images) != 1 {
		t.Fatalf("images=%v", out["images"])
	}
	item, _ := images[0].(map[string]interface{})
	dataURL, _ := item["dataUrl"].(string)
	if !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("dataUrl=%q", dataURL)
	}
}

func TestPollDeclarativeProtocolTaskOnceDownloadsBinaryResult(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks/job-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "job-1", "status": "succeeded"})
		case "/v1/jobs/job-1/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png-bytes"))
		default:
			t.Errorf("unexpected upstream request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter, err := protocol.LoadManifest([]byte(resultEndpointManifest("image", true)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.PollDeclarativeProtocolTaskOnce(store, context.Background(), channelsservice.Input{
		Mode:   "image",
		Prompt: "a cat",
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	}, adapter, "job-1")
	if err != nil || out["mode"] != "image" {
		t.Fatalf("out=%v err=%v", out, err)
	}
}

func TestMapDeclarativeCreateResultKeepsPollingWhenManifestEmpty(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/jobs/job-1/outputs" {
			t.Errorf("unexpected upstream request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"succeeded","outputs":[]}`))
	}))
	defer server.Close()

	adapter, err := protocol.LoadManifest([]byte(resultManifestManifest()))
	if err != nil {
		t.Fatal(err)
	}
	input := channelsservice.Input{Mode: "video", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"}}
	out, err := svc.mapDeclarativeCreateResult(store, context.Background(), input, adapter, protocolRequestFromInput(input), protocol.CreateResult{
		TaskID: "job-1",
		Status: protocol.StatusSucceeded,
	})
	if err != nil || out["taskId"] != "job-1" || out["stage"] != generationsvc.ProtocolLateResultStage {
		t.Fatalf("out=%v err=%v", out, err)
	}
}

func TestFinishProtocolAdapterResultJSONManifest(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	adapter, err := protocol.LoadManifest([]byte(resultManifestManifest()))
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"status":"succeeded","outputs":[{"url":"/view?filename=result.mp4"}]}`,
		`{"status":"succeeded","outputs":[{"url":"media/result.mp4"}]}`,
		`{"status":"succeeded","outputs":[]}`,
	} {
		downloads := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/jobs/job-1/outputs":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			case "/view", "/v1/jobs/job-1/media/result.mp4":
				downloads++
				w.Header().Set("Content-Type", "video/mp4")
				_, _ = w.Write([]byte("video bytes"))
			default:
				t.Errorf("unexpected upstream request: %s", r.URL.Path)
				http.NotFound(w, r)
			}
		}))
		input := channelsservice.Input{Mode: "video", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"}}
		result, err := svc.finishProtocolAdapterResult(store, context.Background(), input, adapter, protocolRequestFromInput(input), "video", "job-1", nil)
		server.Close()
		if body == `{"status":"succeeded","outputs":[]}` {
			if !errors.Is(err, generationsvc.ErrProtocolResultNotReady) || downloads != 0 {
				t.Fatalf("empty manifest: result=%v error=%v downloads=%d", result, err, downloads)
			}
			continue
		}
		if err != nil || downloads != 1 || result["mode"] != "video" {
			t.Fatalf("download body=%s result=%v error=%v downloads=%d", body, result, err, downloads)
		}
	}
}

func TestFinishProtocolAdapterResultKeepsInlineMedia(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "result endpoint should not be called", http.StatusBadGateway)
	}))
	defer server.Close()

	adapter, err := protocol.LoadManifest([]byte(resultEndpointManifest("image", true)))
	if err != nil {
		t.Fatal(err)
	}
	input := channelsservice.Input{Mode: "image", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"}}
	out, err := svc.finishProtocolAdapterResult(store, context.Background(), input, adapter, protocolRequestFromInput(input), "image", "job-1", &protocol.Result{
		Images: []protocol.MediaReference{{DataURL: "data:image/png;base64,iVBORw0KGgo=", MIMEType: "image/png"}},
	})
	if err != nil || hits != 0 || out["mode"] != "image" {
		t.Fatalf("hits=%d out=%v err=%v", hits, out, err)
	}
}

func resultEndpointManifest(capability string, withResult bool) string {
	result := ""
	if withResult {
		result = `,"result":{"method":"GET","path":"/v1/jobs/{{taskId}}/content"},"poll":{"method":"GET","path":"/v1/tasks/{{taskId}}"}`
	}
	return `{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-result-endpoint","version":"1.0.0","name":"Test","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-result-endpoint","label":"Test","capabilities":["` + capability + `"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/v1/gen"}` + result + `,
			"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultUrlPaths":["data.0.url"],"resultKind":"` + capability + `"}}]}
	}`
}

func resultManifestManifest() string {
	return `{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-result-manifest","version":"1.0.0","name":"Test","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-result-manifest","label":"Test","capabilities":["video"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/v1/jobs"},
			"poll":{"method":"GET","path":"/v1/jobs/{{taskId}}"},
			"result":{"method":"GET","path":"/v1/jobs/{{taskId}}/outputs"},
			"response":{"taskIdPaths":["id","job_id"],"statusPaths":["status"],"resultUrlPaths":["outputs.0.url"],"resultKind":"video"}}]}
	}`
}
