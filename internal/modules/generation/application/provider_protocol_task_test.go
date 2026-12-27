package application

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	channelsservice "mfncanvas/internal/modules/channels/service"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	generationservice "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/protocol"
)

func TestRunDeclarativeProtocolTaskSyncCreate(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"url": "data:image/png;base64,iVBORw0KGgo="}},
		})
	}))
	defer server.Close()

	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-sync-image","version":"1.0.0","name":"Test","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-sync-image","label":"Test","capabilities":["image"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/gen","body":{"prompt":"request.prompt"}},
			"response":{"resultUrlPaths":["data.0.url"],"resultKind":"image"}}]}
	}`)
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	input := channelsservice.Input{
		Mode:   "image",
		Prompt: "a cat",
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m", InterfaceType: "test-sync-image"},
	}
	out, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
	if err != nil {
		t.Fatalf("svc.RunDeclarativeProtocolTask: %v", err)
	}
	if out["mode"] != "image" {
		t.Fatalf("mode=%v", out["mode"])
	}
}

func TestRunDeclarativeProtocolTaskAsyncPoll(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var polled atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gen":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]string{"id": "task-1", "status": "processing"},
			})
		case "/v1/tasks/task-1":
			polled.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"id": "task-1", "status": "completed", "outputs": []string{"data:image/png;base64,iVBORw0KGgo="}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-async-image","version":"1.0.0","name":"Test","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-async-image","label":"Test","capabilities":["image"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/gen"},
			"poll":{"method":"GET","path":"/v1/tasks/{{taskId}}"},
			"response":{"taskIdPaths":["data.id"],"statusPaths":["data.status"],"resultUrlPaths":["data.outputs.0"],"resultKind":"image"}}]}
	}`)
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	request := protocolRequestFromInput(channelsservice.Input{
		Mode:   "image",
		Prompt: "a cat",
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	})
	input := channelsservice.Input{
		Mode:   "image",
		Prompt: "a cat",
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m", InterfaceType: "test-async-image"},
	}
	policy := generationservice.DeclarativePollPolicy{InitialDelay: 0, Interval: 5, MaxDuration: time.Minute, Sleep: generationservice.SleepContext}
	out, err := generationservice.RunDeclarativePollLoop(context.Background(), policy, func(ctx context.Context) (generationservice.DeclarativePollOutcome, error) {
		state, err := svc.pollDeclarativeProtocolTask(store, ctx, input, adapter, request, "task-1")
		if err != nil {
			return generationservice.DeclarativePollOutcome{}, err
		}
		switch state.Status {
		case protocol.StatusSucceeded:
			result, err := svc.finishDeclarativeProtocolResult(store, ctx, input, "image", state.Result)
			return generationservice.DeclarativePollOutcome{Done: true, Result: result}, err
		default:
			return generationservice.DeclarativePollOutcome{Delay: policy.Interval}, nil
		}
	})
	if err != nil {
		t.Fatalf("poll loop: %v", err)
	}
	if !polled.Load() {
		t.Fatal("expected poll request")
	}
	if out["mode"] != "image" {
		t.Fatalf("mode=%v", out["mode"])
	}
}

func TestProtocolRequestBodyEncodings(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ref.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("png-bytes"))
	}))
	defer mediaServer.Close()

	jsonPrepared, err := svc.prepareProtocolRequestBody(context.Background(), generationservice.ProtocolTransportConfig{}, protocol.RequestSpec{
		ContentType: "application/json",
		Body:        map[string]any{"prompt": "cat"},
	})
	if err != nil || jsonPrepared.contentType != "application/json" {
		t.Fatalf("json body: type=%s err=%v", jsonPrepared.contentType, err)
	}
	defer jsonPrepared.cleanup()
	raw, _ := io.ReadAll(jsonPrepared.reader)
	if string(raw) != `{"prompt":"cat"}` {
		t.Fatalf("json = %s", raw)
	}

	formPrepared, err := svc.prepareProtocolRequestBody(context.Background(), generationservice.ProtocolTransportConfig{}, protocol.RequestSpec{
		ContentType: "application/x-www-form-urlencoded",
		Body:        map[string]any{"b": "two", "a": []any{"1", "3"}, "n": float64(4)},
	})
	if err != nil || formPrepared.contentType != "application/x-www-form-urlencoded" {
		t.Fatalf("form body: type=%s err=%v", formPrepared.contentType, err)
	}
	defer formPrepared.cleanup()
	formRaw, _ := io.ReadAll(formPrepared.reader)
	if string(formRaw) != "a=1&a=3&b=two&n=4" {
		t.Fatalf("form = %s", formRaw)
	}

	spec := protocol.RequestSpec{
		ContentType: "multipart/form-data",
		Body:        map[string]any{"kind": "image"},
		Files: []protocol.RequestFilePart{
			{Name: "file", Filename: "ref.png", MIMEType: "image/png", Reference: protocol.MediaReference{DataURL: "data:image/png;base64,aW1hZ2U="}},
			{Name: "remote", Filename: "remote.png", Reference: protocol.MediaReference{URL: mediaServer.URL + "/ref.png"}},
		},
	}
	mpPrepared, err := svc.prepareProtocolRequestBody(context.Background(), generationservice.ProtocolTransportConfig{BaseURL: mediaServer.URL}, spec)
	if err != nil {
		t.Fatalf("multipart: %v", err)
	}
	defer mpPrepared.cleanup()
	mediaType, params, err := mime.ParseMediaType(mpPrepared.contentType)
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		t.Fatalf("content type %s err=%v", mpPrepared.contentType, err)
	}
	form, err := multipart.NewReader(mpPrepared.reader, params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer form.RemoveAll()
	if got := form.Value["kind"]; len(got) != 1 || got[0] != "image" {
		t.Fatalf("kind = %#v", form.Value["kind"])
	}
	inline := readFormFile(t, form, "file")
	if string(inline) != "image" {
		t.Fatalf("inline file = %q", inline)
	}
	remote := readFormFile(t, form, "remote")
	if string(remote) != "png-bytes" {
		t.Fatalf("remote file = %q", remote)
	}

	octetPrepared, err := svc.prepareProtocolRequestBody(context.Background(), generationservice.ProtocolTransportConfig{}, protocol.RequestSpec{
		ContentType: "application/octet-stream",
		Body:        []byte("bin"),
	})
	if err != nil || octetPrepared.contentType != "application/octet-stream" {
		t.Fatalf("octet: type=%s err=%v", octetPrepared.contentType, err)
	}
	defer octetPrepared.cleanup()
	octetRaw, _ := io.ReadAll(octetPrepared.reader)
	if string(octetRaw) != "bin" {
		t.Fatalf("octet = %q", octetRaw)
	}
	if _, err := svc.prepareProtocolRequestBody(context.Background(), generationservice.ProtocolTransportConfig{}, protocol.RequestSpec{ContentType: "text/plain", Body: "x"}); err == nil {
		t.Fatal("expected unsupported content type")
	}
}

func TestProtocolUploadBeforeCreate(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var fileID atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/uploads":
			mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "multipart/form-data" {
				http.Error(w, "bad type", http.StatusBadRequest)
				return
			}
			form, err := multipart.NewReader(r.Body, params["boundary"]).ReadForm(1 << 20)
			if err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			defer form.RemoveAll()
			headers := form.File["file"]
			if len(headers) != 1 || len(form.Value["kind"]) != 1 || form.Value["kind"][0] != "image" {
				http.Error(w, "bad upload", http.StatusBadRequest)
				return
			}
			file, openErr := headers[0].Open()
			if openErr != nil {
				http.Error(w, "bad file", http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(file)
			_ = file.Close()
			if string(data) != "image" {
				http.Error(w, "bad bytes", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "asset-1"})
		case "/v1/gen":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			fileID.Store(payload["fileId"])
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := &declarativeProtocolStub{
		createSpec: func(request protocol.GenerationRequest) (protocol.RequestSpec, error) {
			id, _ := request.Images[0].Metadata[protocol.MediaUploadIDKey].(string)
			return protocol.RequestSpec{Method: http.MethodPost, Path: "/v1/gen", ContentType: "application/json", Body: map[string]any{"fileId": id, "prompt": request.Prompt}}, nil
		},
		parseCreate: func([]byte) (protocol.CreateResult, error) {
			return protocol.CreateResult{Status: protocol.StatusSucceeded, Result: &protocol.Result{Images: []protocol.MediaReference{{DataURL: "data:image/png;base64,iVBORw0KGgo="}}}}, nil
		},
		kinds: []string{"image"},
		buildUpload: func(media protocol.MediaReference) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{
				Method: http.MethodPost, Path: "/v1/uploads", ContentType: "multipart/form-data",
				Body:  map[string]any{"kind": media.Kind},
				Files: []protocol.RequestFilePart{{Name: "file", Filename: "ref.png", MIMEType: "image/png", Reference: media}},
			}, nil
		},
		parseUpload: func(body []byte) (string, error) {
			var payload struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(body, &payload); err != nil || payload.ID == "" {
				return "", errors.New("missing upload id")
			}
			return payload.ID, nil
		},
	}
	input := channelsservice.Input{
		Mode:   "image",
		Prompt: "a cat",
		Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
		ReferenceImages: []channelsservice.Media{{
			DataURL: "data:image/png;base64,aW1hZ2U=", Name: "ref.png", MimeType: "image/png",
		}},
	}
	if _, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter); err != nil {
		t.Fatalf("svc.RunDeclarativeProtocolTask: %v", err)
	}
	if fileID.Load() != "asset-1" {
		t.Fatalf("create fileId = %#v", fileID.Load())
	}
}

func TestProtocolReceiptLookupOnRetryableCreate(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var receipts atomic.Int32
	var sawKey atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/gen":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/orders":
			receipts.Add(1)
			if r.URL.Query().Get("key") != "" {
				sawKey.Store(true)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"state": "accepted", "id": "task-9"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := receiptLookupStub(func([]byte) (protocol.CreateResult, error) {
		return protocol.CreateResult{}, errors.New("create body should not be parsed after HTTP failure")
	})
	out, err := svc.SubmitDeclarativeProtocolTask(store, context.Background(), channelsservice.Input{
		Mode: "video", Prompt: "street", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	}, adapter)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if out["taskId"] != "task-9" || receipts.Load() != 1 || !sawKey.Load() {
		t.Fatalf("out=%v receipts=%d key=%v", out, receipts.Load(), sawKey.Load())
	}
}

func TestProtocolReceiptLookupOnMissingTaskID(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var receipts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gen":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/v1/orders":
			receipts.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]string{"state": "accepted", "id": "task-from-receipt"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := receiptLookupStub(func([]byte) (protocol.CreateResult, error) {
		return protocol.CreateResult{}, nil
	})
	out, err := svc.SubmitDeclarativeProtocolTask(store, context.Background(), channelsservice.Input{
		Mode: "video", Prompt: "street", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	}, adapter)
	if err != nil || out["taskId"] != "task-from-receipt" || receipts.Load() != 1 {
		t.Fatalf("out=%v err=%v receipts=%d", out, err, receipts.Load())
	}
}

func TestProtocolReceiptSkipsPermanentCreateFailure(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var receipts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/orders" {
			receipts.Add(1)
		}
		http.Error(w, "bad prompt", http.StatusBadRequest)
	}))
	defer server.Close()
	adapter := receiptLookupStub(func([]byte) (protocol.CreateResult, error) {
		t.Fatal("parse should not run")
		return protocol.CreateResult{}, nil
	})
	_, err := svc.SubmitDeclarativeProtocolTask(store, context.Background(), channelsservice.Input{
		Mode: "video", Prompt: "street", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	}, adapter)
	if err == nil || !strings.Contains(err.Error(), "上游 HTTP 400") || receipts.Load() != 0 {
		t.Fatalf("err=%v receipts=%d", err, receipts.Load())
	}
}

func TestRunDeclarativeDetachedPollDoesNotSleep(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	setTestPrivateUpstreams(t)
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gen":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "task-1"})
		case "/v1/tasks/task-1":
			polls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "processing"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := &declarativeProtocolStub{
		meta: protocol.Metadata{DetachedPolling: true, Poll: "/v1/tasks/{{taskId}}"},
		createSpec: func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: http.MethodPost, Path: "/v1/gen", ContentType: "application/json", Body: map[string]any{"prompt": "street"}}, nil
		},
		parseCreate: func([]byte) (protocol.CreateResult, error) {
			return protocol.CreateResult{TaskID: "task-1", Status: protocol.StatusPending, QueueAhead: 600}, nil
		},
		buildPoll: func(poll protocol.PollContext) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: http.MethodGet, Path: "/v1/tasks/" + poll.TaskID}, nil
		},
		parsePoll: func(poll protocol.PollContext, _ []byte) (protocol.PollResult, error) {
			return protocol.PollResult{TaskID: poll.TaskID, Status: protocol.StatusProcessing, Stage: "候车", QueueAhead: 600}, nil
		},
	}
	input := channelsservice.Input{Mode: "video", Prompt: "street", Config: channelsservice.Config{BaseURL: server.URL, APIKey: "k", Model: "m"}}
	start := time.Now()
	_, err := svc.RunDeclarativeProtocolTask(store, context.Background(), input, adapter)
	elapsed := time.Since(start)
	var pending generationservice.ProviderStatePendingError
	if !errors.As(err, &pending) || !pending.Detached || pending.TaskID != "task-1" || pending.Stage != "候车" || pending.PollDelay != 2*time.Minute {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	if polls.Load() != 1 || elapsed >= 2*time.Second {
		t.Fatalf("polls=%d elapsed=%s", polls.Load(), elapsed)
	}

	start = time.Now()
	_, err = svc.PollDeclarativeProtocolTaskOnce(store, context.Background(), input, adapter, "task-1")
	elapsed = time.Since(start)
	pending = generationservice.ProviderStatePendingError{}
	if !errors.As(err, &pending) || !pending.Detached || pending.PollDelay != 2*time.Minute || elapsed >= 2*time.Second || polls.Load() != 2 {
		t.Fatalf("once pending=%+v err=%v polls=%d elapsed=%s", pending, err, polls.Load(), elapsed)
	}
}

func readFormFile(t *testing.T, form *multipart.Form, name string) []byte {
	t.Helper()
	headers := form.File[name]
	if len(headers) != 1 {
		t.Fatalf("file %s count = %d", name, len(headers))
	}
	file, err := headers[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func receiptLookupStub(parseCreate func([]byte) (protocol.CreateResult, error)) *declarativeProtocolStub {
	return &declarativeProtocolStub{
		receipt: &protocol.ReceiptPolicy{},
		createSpec: func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: http.MethodPost, Path: "/v1/gen", ContentType: "application/json", Body: map[string]any{"prompt": "street"}}, nil
		},
		parseCreate: parseCreate,
		buildReceipt: func(request protocol.GenerationRequest) (protocol.RequestSpec, error) {
			key, _ := request.Extra["idempotencyKey"].(string)
			return protocol.RequestSpec{Method: http.MethodGet, Path: "/v1/orders", Query: map[string][]string{"key": {key}}}, nil
		},
		parseReceipt: func(body []byte) (protocol.ReceiptResult, error) {
			var payload struct {
				State string `json:"state"`
				ID    string `json:"id"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				return protocol.ReceiptResult{}, err
			}
			return protocol.ReceiptResult{State: payload.State, TaskID: payload.ID}, nil
		},
	}
}

type declarativeProtocolStub struct {
	meta         protocol.Metadata
	createSpec   func(protocol.GenerationRequest) (protocol.RequestSpec, error)
	parseCreate  func([]byte) (protocol.CreateResult, error)
	buildPoll    func(protocol.PollContext) (protocol.RequestSpec, error)
	parsePoll    func(protocol.PollContext, []byte) (protocol.PollResult, error)
	kinds        []string
	buildUpload  func(protocol.MediaReference) (protocol.RequestSpec, error)
	parseUpload  func([]byte) (string, error)
	receipt      *protocol.ReceiptPolicy
	buildReceipt func(protocol.GenerationRequest) (protocol.RequestSpec, error)
	parseReceipt func([]byte) (protocol.ReceiptResult, error)
}

func (s *declarativeProtocolStub) Metadata() protocol.Metadata { return s.meta }

func (s *declarativeProtocolStub) BuildCreate(_ context.Context, call protocol.RequestContext) (protocol.RequestSpec, error) {
	return s.createSpec(call.Request)
}

func (s *declarativeProtocolStub) ParseCreate(_ context.Context, body []byte) (protocol.CreateResult, error) {
	return s.parseCreate(body)
}

func (s *declarativeProtocolStub) BuildPoll(_ context.Context, poll protocol.PollContext) (protocol.RequestSpec, error) {
	if s.buildPoll == nil {
		return protocol.RequestSpec{}, errors.New("poll not implemented")
	}
	return s.buildPoll(poll)
}

func (s *declarativeProtocolStub) ParsePoll(_ context.Context, poll protocol.PollContext, body []byte) (protocol.PollResult, error) {
	if s.parsePoll == nil {
		return protocol.PollResult{}, errors.New("poll parser missing")
	}
	return s.parsePoll(poll, body)
}

func (s *declarativeProtocolStub) BuildCancel(context.Context, protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, errors.New("cancel not implemented")
}

func (s *declarativeProtocolStub) UploadKinds() []string { return s.kinds }

func (s *declarativeProtocolStub) BuildUpload(_ context.Context, _ protocol.RequestContext, media protocol.MediaReference) (protocol.RequestSpec, error) {
	if s.buildUpload == nil {
		return protocol.RequestSpec{}, errors.New("upload not implemented")
	}
	return s.buildUpload(media)
}

func (s *declarativeProtocolStub) ParseUpload(_ context.Context, body []byte) (string, error) {
	if s.parseUpload == nil {
		return "", errors.New("upload parser missing")
	}
	return s.parseUpload(body)
}

func (s *declarativeProtocolStub) ReceiptPolicy() *protocol.ReceiptPolicy { return s.receipt }

func (s *declarativeProtocolStub) BuildReceipt(_ context.Context, call protocol.RequestContext) (protocol.RequestSpec, error) {
	if s.buildReceipt == nil {
		return protocol.RequestSpec{}, errors.New("receipt not implemented")
	}
	return s.buildReceipt(call.Request)
}

func (s *declarativeProtocolStub) ParseReceipt(_ context.Context, body []byte) (protocol.ReceiptResult, error) {
	if s.parseReceipt == nil {
		return protocol.ReceiptResult{}, errors.New("receipt parser missing")
	}
	return s.parseReceipt(body)
}

var (
	_ protocol.Adapter            = (*declarativeProtocolStub)(nil)
	_ protocol.MediaUploadAdapter = (*declarativeProtocolStub)(nil)
	_ protocol.ReceiptAdapter     = (*declarativeProtocolStub)(nil)
)
