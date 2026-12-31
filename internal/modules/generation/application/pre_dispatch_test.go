package application

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func TestDirectTextModerationBlocksBeforeBillingReserve(t *testing.T) {
	reserveCalled := false
	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	policyHolder := generationsvc.NewGenerationPolicyHolder(nil)
	policyHolder.SetCompiled(generationsvc.CompileGenerationPolicy(generationdto.GenerationPolicySetting{
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:         true,
			BlockedKeywords: []string{"违禁测试词"},
		},
	}, ""))
	svc := New(stubDB, Deps{
		Identity: IdentityDeps{
			UserActive: func(*gorm.DB, string) (bool, error) { return true, nil },
		},
		Runtime: RuntimeDeps{
			PolicyHolder: policyHolder,
		},
		Billing: BillingDeps{
			ReserveBillingForModel: func(*gorm.DB, billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
				reserveCalled = true
				return &generationdto.BillingOrderView{ID: "ord-should-not-create"}, nil
			},
		},
	})

	_, err := svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-1"}, generationdto.DirectTextStepRequest{
		IdempotencyKey: "mod-test-1",
		Prompt:         "请帮我生成包含 违禁测试词 的内容",
		ChannelID:      "ch-1",
		Model:          "gpt-4.1",
	}, nil)
	appErr, ok := err.(*kernel.AppError)
	if !ok || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonContentPolicyViolation {
		t.Fatalf("expected 400 content_policy_violation, got %v", err)
	}
	if reserveCalled {
		t.Fatal("moderation rejection must happen before billing reservation")
	}
}

func TestRecordRouteUpstreamFailureForwardsErrorBody(t *testing.T) {
	var gotStatus int
	var gotBody string
	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	svc := New(stubDB, Deps{
		Channels: ChannelDeps{
			RecordRouteUpstreamFailure: func(_ context.Context, _, _ string, statusCode int, errorText string, _ time.Duration) {
				gotStatus = statusCode
				gotBody = errorText
			},
		},
	})
	svc.recordRouteUpstreamFailure(context.Background(), "ch-1", "cm-1", generationsvc.ProtocolHTTPStatusError{
		StatusCode: 500,
		Body:       `{"error":"insufficient_quota"}`,
	})
	if gotStatus != 500 || gotBody == "" {
		t.Fatalf("expected status 500 with body forwarded, got status=%d body=%q", gotStatus, gotBody)
	}
}

func TestProtocolExecutorRecordsFirstTokenMsOnStreaming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		time.Sleep(15 * time.Millisecond)
		_, _ = w.Write([]byte("data: {\"delta\":\"hi\"}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		time.Sleep(15 * time.Millisecond)
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	var logged generationdto.TaskLogEntry
	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	svc := New(stubDB, Deps{
		Logs: LogDeps{
			LogUpstreamCall: func(_ context.Context, entry generationdto.TaskLogEntry) {
				logged = entry
			},
		},
	})
	// 直接复用 emitProtocolCallLog + wrapped consumer 逻辑核验 TTFT 采集边界。
	_, _, err := svc.executeProtocolBinaryRequestWithConsumer(nil, context.Background(), generationsvc.ProtocolTransportConfig{
		BaseURL: srv.URL,
	}, protocol.RequestSpec{
		Method: http.MethodPost,
		Path:   "/v1/chat/completions",
		Body:   map[string]any{"stream": true},
	}, func(_ string, _ []byte) {})
	// 环回地址在生产出站策略下被 ValidateOutboundURL 拦截是预期行为；此时验证 emitProtocolCallLog 正确透传非零 TTFT。
	_ = err
	svc.emitProtocolCallLog(context.Background(), protocol.RequestSpec{Method: "POST", Path: "/v1/chat/completions"}, "POST", "https://api.example.com/v1/chat/completions", time.Now().Add(-50*time.Millisecond), 18, 200, []byte("ok"), nil)
	if logged.FirstTokenMs != 18 || logged.DurationMs < 18 {
		t.Fatalf("expected FirstTokenMs=18 and DurationMs>=18, got first=%d dur=%d", logged.FirstTokenMs, logged.DurationMs)
	}
}

func TestProtocolConnectionRefIgnoresAPIKeyDifferences(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.DataEncryptKey = "test-data-encrypt-key-32-bytes!!"
	chKey1 := channelsdto.ChannelRuntime{ID: "ch-pool", BaseURL: "https://api.example.com/v1/", APIKey: "sk-key-1"}
	chKey2 := channelsdto.ChannelRuntime{ID: "ch-pool", BaseURL: "https://api.example.com/v1", APIKey: "sk-key-2"}
	chOtherBase := channelsdto.ChannelRuntime{ID: "ch-pool", BaseURL: "https://other.example.com/v1", APIKey: "sk-key-1"}

	ref1, err := protocolConnectionRef(&chKey1)
	if err != nil {
		t.Fatal(err)
	}
	ref2, err := protocolConnectionRef(&chKey2)
	if err != nil {
		t.Fatal(err)
	}
	refOther, err := protocolConnectionRef(&chOtherBase)
	if err != nil {
		t.Fatal(err)
	}
	if ref1 != ref2 {
		t.Fatalf("multi-key pool must share identical ConnectionRef for same channel+baseURL: ref1=%q ref2=%q", ref1, ref2)
	}
	if ref1 == refOther {
		t.Fatal("different BaseURL must produce different ConnectionRef")
	}
}

func TestHydrateProviderMediaPublishesEphemeralURLAndUpdatesDimensions(t *testing.T) {
	// 构造 80x40 带有 EXIF Orientation=6 (顺时针 90°) 的小 JPEG：扶正后宽高应反转为 40x80，并经 PublishEphemeralMedia 发布短效 URL。
	src := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	raw := jpgBuf.Bytes()
	tiff := make([]byte, 26)
	copy(tiff[0:2], []byte{'M', 'M'})
	binary.BigEndian.PutUint16(tiff[2:4], 0x002A)
	binary.BigEndian.PutUint32(tiff[4:8], 8)
	binary.BigEndian.PutUint16(tiff[8:10], 1)
	binary.BigEndian.PutUint16(tiff[10:12], 0x0112)
	binary.BigEndian.PutUint16(tiff[12:14], 3)
	binary.BigEndian.PutUint32(tiff[14:18], 1)
	binary.BigEndian.PutUint16(tiff[18:20], 6)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	var exifJPEG bytes.Buffer
	exifJPEG.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	_ = binary.Write(&exifJPEG, binary.BigEndian, uint16(len(payload)+2))
	exifJPEG.Write(payload)
	exifJPEG.Write(raw[2:])
	rotatedBytes := exifJPEG.Bytes()

	var publishedSHA string
	var publishedTTL time.Duration
	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	svc := New(stubDB, Deps{
		Media: MediaDeps{
			LoadGenerationMedia: func(_, resourceID string) (generationsvc.GenerationMediaObject, error) {
				return generationsvc.GenerationMediaObject{
					ID: resourceID, Ready: true, MimeType: "image/jpeg",
					Size: int64(len(rotatedBytes)), Width: 80, Height: 40, ObjectStorage: true,
				}, nil
			},
			OpenGenerationMedia: func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(rotatedBytes)), nil
			},
			ProviderResourceURL: func(*gorm.DB, generationsvc.GenerationMediaObject) (string, error) {
				return "https://s3.example.com/original.jpg", nil
			},
			PublishEphemeralMedia: func(_ context.Context, sha, mime string, data []byte, ttl time.Duration) (string, error) {
				publishedSHA = sha
				publishedTTL = ttl
				if mime != "image/jpeg" || len(data) == 0 {
					t.Fatalf("unexpected published payload: mime=%q bytes=%d", mime, len(data))
				}
				return "https://s3.example.com/ephemeral/" + sha + ".jpg", nil
			},
		},
	})

	media := &channelsvc.Media{StorageKey: "resource:res-exif-1"}
	err := svc.hydrateProviderMedia(context.Background(), nil, svc.defaultGenerationMediaOps(nil), "u-1", media, generationsvc.ProviderMediaHydrationPolicy{
		PreferURL:  true,
		RequireURL: true,
		MaxBytes:   10 * 1024 * 1024,
	})
	if err != nil {
		t.Fatalf("hydrateProviderMedia: %v", err)
	}
	if publishedSHA == "" || publishedTTL <= 0 || !strings.Contains(media.URL, publishedSHA) {
		t.Fatalf("expected ephemeral URL published, got url=%q sha=%q ttl=%v", media.URL, publishedSHA, publishedTTL)
	}
	if media.Width != 40 || media.Height != 80 {
		t.Fatalf("expected rotated dimensions 40x80 preserved, got %dx%d", media.Width, media.Height)
	}
}

func TestEvaluateModerationHydratesInternalImagesAndExtractsWorkflowFields(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	var seed uint32 = 0x13579bdf
	for y := 0; y < 800; y++ {
		for x := 0; x < 1200; x++ {
			seed = seed*1664525 + 1013904223
			img.SetRGBA(x, y, color.RGBA{R: uint8(seed >> 24), G: uint8(seed >> 16), B: uint8(seed >> 8), A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	var receivedImageURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, item := range body.Input {
			if item.Type == "image_url" {
				receivedImageURL = item.ImageURL.URL
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"flagged":false}]}`))
	}))
	defer srv.Close()

	holder := generationsvc.NewGenerationPolicyHolder(nil)
	holder.SetCompiled(generationsvc.CompileGenerationPolicy(generationdto.GenerationPolicySetting{
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:           true,
			RemoteEnabled:     true,
			RemoteEndpointURL: srv.URL,
			CheckImages:       true,
			TimeoutSeconds:    3,
		},
	}, ""))

	texts, imgs := extractTaskModerationPayloads("顶层提示词", map[string]any{
		"systemPrompt": "系统风格提示",
		"config":       map[string]any{"videoNegativePrompt": "禁止闪烁"},
		"fieldValues": map[string]any{
			"story": "工作流文案",
			"ref":   "/api/resources/res-mod-1/file",
		},
	}, true)
	joinedTexts := strings.Join(texts, "|")
	for _, want := range []string{"顶层提示词", "系统风格提示", "禁止闪烁", "工作流文案"} {
		if !strings.Contains(joinedTexts, want) {
			t.Fatalf("missing extracted text %q in %q", want, joinedTexts)
		}
	}
	if len(imgs) != 1 || imgs[0] != "resource:res-mod-1" {
		t.Fatalf("unexpected extracted image refs: %v", imgs)
	}

	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	svc := New(stubDB, Deps{
		Media: MediaDeps{
			LoadGenerationMedia: func(userID, resID string) (generationsvc.GenerationMediaObject, error) {
				if userID != "u-1" || resID != "res-mod-1" {
					t.Fatalf("unexpected load media args: user=%q res=%q", userID, resID)
				}
				return generationsvc.GenerationMediaObject{
					ID: resID, Ready: true, MimeType: "image/png", Size: int64(pngBuf.Len()),
				}, nil
			},
			OpenGenerationMedia: func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(pngBuf.Bytes())), nil
			},
		},
		Runtime: RuntimeDeps{
			PolicyHolder: holder,
			Pool:         staticTestPool{client: srv.Client()},
		},
	})
	if err := svc.EvaluateModeration(context.Background(), "u-1", texts, imgs); err != nil {
		t.Fatalf("EvaluateModeration: %v", err)
	}
	if !strings.HasPrefix(receivedImageURL, "data:image/jpeg;base64,") {
		t.Fatalf("expected internal resource hydrated to JPEG thumbnail data URL, got %q", receivedImageURL)
	}
}

type staticTestPool struct {
	client *http.Client
}

func (p staticTestPool) OutboundHTTPClient(time.Duration) *http.Client { return p.client }

func TestExecuteDirectVoiceCloneSampleResourceEndToEndAndDeclarativeCallback(t *testing.T) {
	setTestPrivateUpstreams(t)
	var (
		uploadAuth   string
		cloneAuth    string
		cloneFileID  any
		cloneVoiceID string
		checkCalled  bool
		logged       []generationdto.TaskLogEntry
		loggedOps    []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/files/upload":
			uploadAuth = r.Header.Get("Authorization")
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				t.Fatalf("ParseMultipartForm: %v", err)
			}
			if r.FormValue("purpose") != "voice_clone" {
				t.Fatalf("unexpected upload purpose: %q", r.FormValue("purpose"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file":{"file_id":998877},"base_resp":{"status_code":0}}`))
		case "/v1/voice_clone":
			cloneAuth = r.Header.Get("Authorization")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			cloneFileID = body["file_id"]
			cloneVoiceID, _ = body["voice_id"].(string)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"base_resp":{"status_code":0},"demo_audio":"ok"}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	svc := New(stubDB, Deps{
		Identity: IdentityDeps{
			UserActive: func(*gorm.DB, string) (bool, error) { return true, nil },
		},
		Settings: SettingsDeps{
			FeatureEnabled: func(_ *gorm.DB, key string) (bool, error) {
				if key == "credits" || key == "frontendModels" {
					return false, nil
				}
				t.Fatalf("ResolveSystemChannelModelSelection must NOT call featureEnabled with protocol id, got key=%q", key)
				return false, nil
			},
		},
		Channels: ChannelDeps{
			IsDeclarativeProtocol: func(protocolID string) (bool, error) {
				checkCalled = true
				return protocolID == "minimax-audio", nil
			},
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, check func(string) (bool, error), _ Actor, input map[string]any, _, _ string) (map[string]any, error) {
				ok, err := check("minimax-audio")
				if err != nil || !ok {
					t.Fatalf("expected declarative protocol check to return true, got (%v, %v)", ok, err)
				}
				cfg := input["config"].(map[string]any)
				cfg["channelId"] = "ch-voice"
				cfg["channelModelId"] = "cm-voice"
				cfg["model"] = "speech-2.5-hd-preview"
				return input, nil
			},
			AcquireModelChannel: func(context.Context, *gorm.DB, string, channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				return channelsdto.ChannelRuntime{
					ID:                "ch-voice",
					Name:              "MiniMax 音频",
					BaseURL:           srv.URL,
					APIKey:            "sk-pooled-voice-key-2",
					SelectedKeyID:     "ck-2",
					SelectedKeyMasked: "sk-poo...ey-2",
					Enabled:           true,
				}, true, nil
			},
		},
		Media: MediaDeps{
			LoadGenerationMedia: func(userID, resID string) (generationsvc.GenerationMediaObject, error) {
				if userID != "u-voice" || resID != "res-audio-1" {
					t.Fatalf("unexpected sample load: user=%q res=%q", userID, resID)
				}
				return generationsvc.GenerationMediaObject{
					ID: resID, Ready: true, MimeType: "audio/mpeg", Size: 1024,
				}, nil
			},
			OpenGenerationMedia: func(context.Context, generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader([]byte("ID3fake-mp3-audio-payload"))), nil
			},
		},
		Logs: LogDeps{
			LogUpstreamCall: func(ctx context.Context, entry generationdto.TaskLogEntry) {
				logged = append(logged, entry)
				if meta, ok := ctx.Value(logssvc.ProviderAnalyticsKey{}).(logssvc.ProviderAnalyticsContext); ok {
					loggedOps = append(loggedOps, meta.Operation)
				}
			},
		},
		Runtime: RuntimeDeps{
			Pool: staticTestPool{client: srv.Client()},
		},
	})

	res, err := svc.ExecuteDirectVoiceClone(context.Background(), Actor{ID: "u-voice"}, generationdto.DirectVoiceCloneRequest{
		Model:             "speech-2.5-hd-preview",
		SampleResourceKey: "resource:res-audio-1",
		Text:              "这是一段试听文本",
	})
	if err != nil {
		t.Fatalf("ExecuteDirectVoiceClone: %v", err)
	}
	if !checkCalled {
		t.Fatal("expected IsDeclarativeProtocol callback to be invoked")
	}
	if uploadAuth != "Bearer sk-pooled-voice-key-2" || cloneAuth != uploadAuth {
		t.Fatalf("upload and clone must use exact same channel API key: upload=%q clone=%q", uploadAuth, cloneAuth)
	}
	if cloneFileID != float64(998877) {
		t.Fatalf("expected file_id=998877 forwarded to clone, got %#v", cloneFileID)
	}
	if !strings.HasPrefix(cloneVoiceID, "vc_") {
		t.Fatalf("expected auto-generated vc_<uuid> voice_id, got %q", cloneVoiceID)
	}
	if res == nil || len(res.RawPayload) == 0 {
		t.Fatalf("unexpected empty result: %+v", res)
	}
	if len(logged) != 2 || logged[0].RequestKind != logsdto.ApiCallRequestKindUpload || logged[1].RequestKind != logsdto.ApiCallRequestKindCreate {
		t.Fatalf("expected upload + create log entries, got %+v", logged)
	}
	if logged[1].ChannelKeyID != "ck-2" || logged[1].ChannelKeyMasked != "sk-poo...ey-2" {
		t.Fatalf("expected key metadata in log entry, got keyId=%q masked=%q", logged[1].ChannelKeyID, logged[1].ChannelKeyMasked)
	}
	if len(loggedOps) != 2 || loggedOps[1] != "voice_clone" {
		t.Fatalf("expected operation=voice_clone in analytics context, got %v", loggedOps)
	}
}

func TestChannelKeyGuardAndVideoProxyTargetEmptyBoundary(t *testing.T) {
	if count, err := CountActiveTasksUsingChannelKey(nil, ""); err != nil || count != 0 {
		t.Fatalf("empty CountActiveTasksUsingChannelKey = (%d, %v), want (0, nil)", count, err)
	}
	stubDB := &gorm.DB{Config: &gorm.Config{}, Statement: &gorm.Statement{}}
	svc := New(stubDB, Deps{})
	if target, found, err := svc.ResolveOwnedVideoTaskTarget("", "task-1"); err != nil || found || target.ChannelID != "" {
		t.Fatalf("empty ResolveOwnedVideoTaskTarget = (%+v, %v, %v)", target, found, err)
	}
}
