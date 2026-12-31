package application

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func loadOfficialSeedance25Adapter(t *testing.T) protocol.Adapter {
	t.Helper()
	pkgPath := filepath.Join("..", "..", "..", "..", "plugin-packages", "volcengine-ark-seedance-25.yingce-plugin")
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatalf("read seedance25 package: %v", err)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		t.Fatalf("parse seedance25 package: %v", err)
	}
	adapters, err := protocol.LoadInstalledProviders(pkg.ManifestRaw)
	if err != nil {
		t.Fatalf("load seedance25 providers: %v", err)
	}
	for _, adapter := range adapters {
		if adapter.Metadata().ID == "volcengine-ark-seedance-25" {
			return adapter
		}
	}
	t.Fatal("volcengine-ark-seedance-25 adapter missing from package")
	return nil
}

func decodeRequestSpecBody(t *testing.T, spec protocol.RequestSpec) map[string]any {
	t.Helper()
	raw, err := json.Marshal(spec.Body)
	if err != nil {
		t.Fatalf("marshal spec body: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal spec body: %v", err)
	}
	return body
}

func TestProtocolRequestFromInputVideoDraftCreateAndReferenceOnly(t *testing.T) {
	adapter := loadOfficialSeedance25Adapter(t)
	input := channelsvc.Input{
		Mode:   "video",
		Prompt: "生成样片",
		ReferenceImages: []channelsvc.Media{
			{ID: "ref-1", URL: "https://cdn.example/ref.png", Role: "reference_image"},
		},
		Metadata: map[string]any{
			"videoDraft":              true,
			"videoDraftReferenceOnly": true,
		},
		Config: channelsvc.Config{
			Model:              "doubao-seedance-2-5-260628",
			InterfaceType:      "volcengine-ark-seedance-25",
			VQuality:           "480p",
			VideoSeconds:       "5",
			Size:               "16:9",
			VideoGenerateAudio: "true",
		},
	}

	req := protocolRequestFromInput(input)
	if req.VideoDraft == nil || !req.VideoDraft.Create || req.VideoDraft.TaskID != "" {
		t.Fatalf("VideoDraft = %#v, want Create=true TaskID=''", req.VideoDraft)
	}
	if req.Prompt != "" {
		t.Fatalf("reference-only draft must clear placeholder prompt, got %q", req.Prompt)
	}
	if len(req.Images) != 1 || req.Resolution != "480p" {
		t.Fatalf("draft images/resolution = %d/%q, want 1/480p", len(req.Images), req.Resolution)
	}

	spec, err := adapter.BuildCreate(context.Background(), protocol.RequestContext{
		BaseURL: "https://ark.cn-beijing.volces.com",
		Request: req,
	})
	if err != nil {
		t.Fatalf("Seedance 2.5 BuildCreate(reference-only draft) error = %v", err)
	}
	body := decodeRequestSpecBody(t, spec)
	if body["draft"] != true || body["resolution"] != "480p" {
		t.Fatalf("draft body = %#v", body)
	}
	content, _ := body["content"].([]any)
	if len(content) != 1 || content[0].(map[string]any)["type"] != "image_url" {
		t.Fatalf("reference-only draft content must contain only image_url, got %#v", content)
	}
}

func TestProtocolRequestFromInputVideoDraftFinalizeCompilesSeedance25(t *testing.T) {
	adapter := loadOfficialSeedance25Adapter(t)
	for _, targetRes := range []string{"720p", "1080p", "4k"} {
		t.Run(targetRes, func(t *testing.T) {
			input := channelsvc.Input{
				Mode:   "video",
				Prompt: "不得重复传入的原始提示词",
				ReferenceImages: []channelsvc.Media{
					{ID: "img-1", URL: "https://cdn.example/first.png", Role: "first_frame"},
				},
				ReferenceVideos: []channelsvc.Media{
					{ID: "vid-1", URL: "https://cdn.example/ref.mp4", Role: "reference_video"},
				},
				ReferenceAudios: []channelsvc.Media{
					{ID: "aud-1", URL: "https://cdn.example/ref.mp3", Role: "reference_audio"},
				},
				Metadata: map[string]any{
					"videoDraftProviderTaskId": "cgt-draft-25",
				},
				Config: channelsvc.Config{
					Model:              "doubao-seedance-2-5-260628",
					InterfaceType:      "volcengine-ark-seedance-25",
					VQuality:           targetRes,
					VideoSeconds:       "5",
					Size:               "16:9",
					VideoGenerateAudio: "true",
					VideoWatermark:     "true",
				},
			}

			req := protocolRequestFromInput(input)
			if req.VideoDraft == nil || req.VideoDraft.Create || req.VideoDraft.TaskID != "cgt-draft-25" {
				t.Fatalf("VideoDraft = %#v, want Create=false TaskID=cgt-draft-25", req.VideoDraft)
			}
			if req.Prompt != "" || len(req.Inputs) != 0 || len(req.Images) != 0 || len(req.Videos) != 0 || len(req.Audios) != 0 {
				t.Fatalf("finalize must strip prompt and media refs: %+v", req)
			}
			if req.Duration != 0 || req.AspectRatio != "" || req.GenerateAudio || req.Watermark {
				t.Fatalf("finalize must strip duration/ratio/audio/watermark: %+v", req)
			}
			if req.Resolution != targetRes || !reflect.DeepEqual(req.Output, protocol.OutputOptions{Resolution: targetRes}) {
				t.Fatalf("finalize resolution/output = %q / %+v, want %q", req.Resolution, req.Output, targetRes)
			}
			if _, exists := req.Extra["videoSeconds"]; exists {
				t.Fatalf("finalize must delete Extra[videoSeconds], got %#v", req.Extra)
			}

			spec, err := adapter.BuildCreate(context.Background(), protocol.RequestContext{
				BaseURL: "https://ark.cn-beijing.volces.com",
				Request: req,
			})
			if err != nil {
				t.Fatalf("Seedance 2.5 BuildCreate(finalize %s) error = %v", targetRes, err)
			}
			body := decodeRequestSpecBody(t, spec)
			if body["model"] != "doubao-seedance-2-5-260628" || body["resolution"] != targetRes {
				t.Fatalf("finalize body model/resolution = %#v", body)
			}
			content, _ := body["content"].([]any)
			if len(content) != 1 {
				t.Fatalf("finalize content = %#v", content)
			}
			item := content[0].(map[string]any)
			draftTask := item["draft_task"].(map[string]any)
			if item["type"] != "draft_task" || draftTask["id"] != "cgt-draft-25" {
				t.Fatalf("finalize draft_task item = %#v", item)
			}
			for _, omitted := range []string{"duration", "ratio", "generate_audio", "draft", "omni_reference_task_type"} {
				if _, exists := body[omitted]; exists {
					t.Fatalf("finalize body must omit %s: %#v", omitted, body)
				}
			}
		})
	}
}

func TestPrepareVideoDraftTaskAndRequireSameBinding(t *testing.T) {
	store := openTestStore(t)
	userID := "u-draft-" + uuid.NewString()[:8]
	projectID := "proj-draft-" + uuid.NewString()[:8]
	sourceTaskID := "task_draft_" + uuid.NewString()[:8]

	originalBinding := generationsvc.TaskProtocolBinding{
		PluginID:       "volcengine-ark-seedance-25",
		Version:        "1.0.4",
		Digest:         strings.Repeat("aa", 32),
		ProviderID:     "volcengine-ark-seedance-25",
		ChannelID:      "ch-ark-1",
		ChannelModelID: "cm-ark-1",
		UpstreamModel:  "doubao-seedance-2-5-260628",
		ProfileModel:   "doubao-seedance-2-5-260628",
		Capability:     "video",
		ConnectionRef:  "conn-ref-1",
	}
	bindingRaw, err := json.Marshal(originalBinding)
	if err != nil {
		t.Fatal(err)
	}
	sourceInputRaw, err := json.Marshal(map[string]any{
		"mode": "video",
		"metadata": map[string]any{
			"videoDraft":              true,
			"videoDraftReferenceOnly": true,
		},
		"referenceImages": []any{map[string]any{"id": "img-1", "storageKey": "resource:img-1"}},
		"config": map[string]any{
			"size":               "16:9",
			"videoSeconds":       "5",
			"videoGenerateAudio": "true",
			"videoWatermark":     "false",
			"vquality":           "480p",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
		ID:                  sourceTaskID,
		UserID:              userID,
		ProjectID:           projectID,
		Source:              "canvas",
		Type:                "canvas_video",
		Status:              taskstate.TaskStatusSucceeded,
		Operation:           "image_to_video",
		Provider:            "managed",
		Model:               "seedance-2.5",
		LogicalModelID:      "lm-seedance-25",
		RouteID:             "route-ark-primary",
		ChannelModelID:      "cm-ark-1",
		ProviderRequestID:   "cgt-draft-source-1",
		ProtocolBindingJSON: string(bindingRaw),
		InputJSON:           string(sourceInputRaw),
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 创建样片：透传 videoDraftReferenceOnly=true。
	createInput := map[string]any{
		"mode": "video",
		"metadata": map[string]any{
			"videoDraft":              true,
			"videoDraftReferenceOnly": true,
		},
		"config": map[string]any{},
	}
	createReq := generationsvc.CreateTaskRequest{Type: "canvas_video", SourceID: projectID}
	if binding, keyID, err := prepareVideoDraftTask(store, Actor{ID: userID}, &createReq, createInput); err != nil || binding != nil || keyID != "" {
		t.Fatalf("create draft prepareVideoDraftTask = (%+v, %q, %v)", binding, keyID, err)
	}
	if got, _ := createInput["metadata"].(map[string]any)["videoDraftReferenceOnly"].(bool); !got {
		t.Fatal("create draft must preserve videoDraftReferenceOnly=true")
	}

	// 2. 升成片使用不同 LogicalModelID：拒绝 400。
	wrongModelReq := generationsvc.CreateTaskRequest{
		Type:           "canvas_video",
		SourceID:       projectID,
		LogicalModelID: "lm-other-model",
	}
	wrongModelInput := map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraftSourceTaskId": sourceTaskID},
		"config":   map[string]any{"vquality": "1080p"},
	}
	_, _, err = prepareVideoDraftTask(store, Actor{ID: userID}, &wrongModelReq, wrongModelInput)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("mismatched logical model err = %v, want 400 AppError", err)
	}

	// 3. 升成片匹配原 LogicalModelID：返回原绑定、写入 providerTaskId 与 routeId、清理无关标记。
	okReq := generationsvc.CreateTaskRequest{
		Type:           "canvas_video",
		SourceID:       projectID,
		LogicalModelID: "lm-seedance-25",
	}
	okInput := map[string]any{
		"mode": "video",
		"metadata": map[string]any{
			"videoDraftSourceTaskId":  sourceTaskID,
			"videoDraftReferenceOnly": true,
		},
		"config": map[string]any{"vquality": "1080p"},
	}
	gotBinding, _, err := prepareVideoDraftTask(store, Actor{ID: userID}, &okReq, okInput)
	if err != nil || gotBinding == nil {
		t.Fatalf("prepareVideoDraftTask() = (%+v, %v)", gotBinding, err)
	}
	meta := okInput["metadata"].(map[string]any)
	if meta["videoDraftProviderTaskId"] != "cgt-draft-source-1" || meta["videoDraftRouteId"] != "route-ark-primary" {
		t.Fatalf("finalize metadata = %#v", meta)
	}
	if _, exists := meta["videoDraftReferenceOnly"]; exists {
		t.Fatalf("finalize must strip videoDraftReferenceOnly: %#v", meta)
	}

	// 4. requireSameVideoDraftBinding 对任一关键绑定字段变化均拒绝 400。
	if err := requireSameVideoDraftBinding(*gotBinding, string(bindingRaw)); err != nil {
		t.Fatalf("identical binding rejected: %v", err)
	}
	for _, mutate := range []struct {
		name string
		fn   func(*generationsvc.TaskProtocolBinding)
	}{
		{"channel changed", func(b *generationsvc.TaskProtocolBinding) { b.ChannelID = "ch-ark-2" }},
		{"channel model changed", func(b *generationsvc.TaskProtocolBinding) { b.ChannelModelID = "cm-ark-2" }},
		{"digest changed", func(b *generationsvc.TaskProtocolBinding) { b.Digest = strings.Repeat("bb", 32) }},
		{"connection changed", func(b *generationsvc.TaskProtocolBinding) { b.ConnectionRef = "conn-ref-2" }},
		{"upstream model changed", func(b *generationsvc.TaskProtocolBinding) { b.UpstreamModel = "other-upstream" }},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			changed := originalBinding
			mutate.fn(&changed)
			encoded, _ := json.Marshal(changed)
			err := requireSameVideoDraftBinding(*gotBinding, string(encoded))
			var modelErr *channelsvc.ModelError
			if !errors.As(err, &modelErr) || modelErr.Status != 400 {
				t.Fatalf("requireSameVideoDraftBinding(%s) err = %v, want 400 ModelError", mutate.name, err)
			}
		})
	}
}

func TestResolveTaskModelSelectionPassesVideoDraftRequiredRouteID(t *testing.T) {
	var capturedRouteID string
	svc := New(nil, Deps{
		Channels: ChannelDeps{
			ResolveLogicalModelSelection: func(_ *gorm.DB, _ Actor, logicalModelID string, input map[string]any, _, _, requiredRouteID string) (map[string]any, *channelsvc.RoutedModel, error) {
				capturedRouteID = requiredRouteID
				return input, &channelsvc.RoutedModel{
					LogicalModel: channelsdto.LogicalModel{ID: logicalModelID, Code: "seedance-2.5"},
					Route:        channelsdto.LogicalModelRoute{ID: requiredRouteID},
				}, nil
			},
		},
	})
	input := map[string]any{
		"mode": "video",
		"metadata": map[string]any{
			"videoDraftRouteId": "route-locked-1",
		},
		"config": map[string]any{"vquality": "1080p"},
	}
	routed, _, err := svc.resolveTaskModelSelection(nil, Actor{ID: "u-1"}, input, "canvas_video", "image_to_video", "lm-seedance", true)
	if err != nil {
		t.Fatalf("resolveTaskModelSelection() error = %v", err)
	}
	if capturedRouteID != "route-locked-1" || routed == nil || routed.Routed.Route.ID != "route-locked-1" {
		t.Fatalf("capturedRouteID=%q routed=%+v, want route-locked-1", capturedRouteID, routed)
	}
}

func TestCreateTaskVideoDraftFinalizeRejectsBindingMismatchBeforeBilling(t *testing.T) {
	store := openTestStore(t)
	const providerID = "volcengine-ark-seedance-25"
	digest := strings.Repeat("cc", 32)
	registry := newProtocolPinRegistry(t, providerID, digest, strings.Repeat("dd", 32))

	userID := "u-finalize-" + uuid.NewString()[:8]
	projectID := "proj-finalize-" + uuid.NewString()[:8]
	sourceTaskID := "task_src_" + uuid.NewString()[:8]

	ch1 := channelsdto.ChannelRuntime{ID: "ch-1", Name: "Ark-1", BaseURL: "https://ark-1.example", APIKey: "sk-1", Enabled: true}
	ch2 := channelsdto.ChannelRuntime{ID: "ch-2", Name: "Ark-2", BaseURL: "https://ark-2.example", APIKey: "sk-2", Enabled: true}
	connRef1, err := protocolConnectionRef(&ch1)
	if err != nil {
		t.Fatal(err)
	}
	row1 := ChannelModel{
		ID: "cm-1", ChannelID: ch1.ID, ModelKey: "doubao-seedance-2-5-260628", ProviderModelKey: "doubao-seedance-2-5-260628",
		Capability: "video", Protocol: providerID, ProtocolRelease: digest, Enabled: true,
		PriceVersion: 1, CapabilityVersion: 1, CapabilityConfigJSON: `{"version":1}`,
	}
	row2 := ChannelModel{
		ID: "cm-2", ChannelID: ch2.ID, ModelKey: "doubao-seedance-2-5-260628", ProviderModelKey: "doubao-seedance-2-5-260628",
		Capability: "video", Protocol: providerID, ProtocolRelease: digest, Enabled: true,
		PriceVersion: 1, CapabilityVersion: 1, CapabilityConfigJSON: `{"version":1}`,
	}
	origBindingRaw, _ := json.Marshal(generationsvc.TaskProtocolBinding{
		PluginID: "pin-family", Version: "1.0.0", Digest: digest, ProviderID: providerID,
		ChannelID: ch1.ID, ChannelModelID: row1.ID, UpstreamModel: row1.ProviderModelKey,
		ProfileModel: row1.ProviderModelKey, Capability: "video", ConnectionRef: connRef1,
	})
	srcInputRaw, _ := json.Marshal(map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"size": "16:9", "videoSeconds": "5", "vquality": "480p"},
	})
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
		ID: sourceTaskID, UserID: userID, ProjectID: projectID, Source: "canvas", Type: "canvas_video",
		Status: taskstate.TaskStatusSucceeded, Operation: "text_to_video", Provider: providerID, Model: row1.ModelKey,
		ChannelModelID: row1.ID, ProviderRequestID: "cgt-draft-ch1", ProtocolBindingJSON: string(origBindingRaw),
		InputJSON: string(srcInputRaw),
	}); err != nil {
		t.Fatal(err)
	}

	billingCalled := false
	svc := New(store, Deps{
		Settings: SettingsDeps{
			FeatureEnabled: func(_ *gorm.DB, key string) (bool, error) {
				if key == "frontendModels" {
					return false, nil
				}
				return true, nil
			},
		},
		Channels: ChannelDeps{
			GetModelChannel: func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
				switch id {
				case ch1.ID:
					return ch1, true, nil
				case ch2.ID:
					return ch2, true, nil
				default:
					return channelsdto.ChannelRuntime{}, false, nil
				}
			},
			GetChannelModel: func(_ *gorm.DB, channelID, _ string) (ChannelModel, bool, error) {
				switch channelID {
				case ch1.ID:
					return row1, true, nil
				case ch2.ID:
					return row2, true, nil
				default:
					return ChannelModel{}, false, nil
				}
			},
			AttachChannelModelPriceTiers: func(_ *gorm.DB, _ *ChannelModel) error { return nil },
			IsDeclarativeProtocol:        func(string) (bool, error) { return true, nil },
			ValidateTaskCapability:       func(*gorm.DB, map[string]any) error { return nil },
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, _ func(string) (bool, error), _ Actor, input map[string]any, _, _ string) (map[string]any, error) {
				cfg := input["config"].(map[string]any)
				cfg["interfaceType"] = providerID
				cfg["protocolRelease"] = digest
				cfg["priceRevision"] = int64(1)
				cfg["profileRevision"] = int64(1)
				cfg["providerModelKey"] = row2.ProviderModelKey
				return input, nil
			},
		},
		Billing: BillingDeps{
			QuoteModelPrice: func(*gorm.DB, billingsvc.QuoteRequest) error {
				billingCalled = true
				return nil
			},
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})

	// 单渠道模式升成片尝试切换至 ch-2：必须在计费前被 requireSameVideoDraftBinding 拒绝（400）。
	_, err = svc.CreateTask(context.Background(), Actor{ID: userID}, generationsvc.CreateTaskRequest{
		IdempotencyKey: "idem-finalize-cross-channel",
		Type:           "canvas_video",
		SourceID:       projectID,
		Prompt:         "升成片",
		Input: map[string]any{
			"mode":     "video",
			"metadata": map[string]any{"videoDraftSourceTaskId": sourceTaskID},
			"config": map[string]any{
				"channelId": ch2.ID,
				"model":     row2.ModelKey,
				"vquality":  "1080p",
			},
		},
	})
	var modelErr *channelsvc.ModelError
	if !errors.As(err, &modelErr) || modelErr.Status != 400 || !strings.Contains(err.Error(), "原样片的渠道、模型或协议版本已变化") {
		t.Fatalf("cross-channel finalize err = %v, want 400 binding mismatch ModelError", err)
	}
	if billingCalled {
		t.Fatal("cross-channel finalize must be rejected before billing")
	}
}

func TestCanAttemptTaskRouteSwitchRejectsVideoDraftFinalize(t *testing.T) {
	baseTask := func(metadata map[string]any) *generationdto.Task {
		raw, _ := json.Marshal(map[string]any{
			"mode":     "video",
			"metadata": metadata,
		})
		return &generationdto.Task{
			ID:                    "task_route_guard",
			Status:                taskstate.TaskStatusRunning,
			LogicalModelID:        "lm-seedance-25",
			RouteID:               "route-1",
			ProviderDispatchState: generationdto.ProviderDispatchPending,
			InputJSON:             string(raw),
		}
	}

	if !canAttemptTaskRouteSwitch(baseTask(map[string]any{})) {
		t.Fatal("regular pending logical video task should allow route switch")
	}
	if !canAttemptTaskRouteSwitch(baseTask(map[string]any{"videoDraft": true})) {
		t.Fatal("draft creation task without upstream draft ID should still allow route switch")
	}
	if canAttemptTaskRouteSwitch(baseTask(map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"})) {
		t.Fatal("finalize task with videoDraftProviderTaskId must forbid route switch")
	}
	if canAttemptTaskRouteSwitch(baseTask(map[string]any{"videoDraftSourceTaskId": "task_draft_1"})) {
		t.Fatal("finalize task with videoDraftSourceTaskId must forbid route switch")
	}

	// 验证 trySwitchFailedTaskRoute 同样直接短路返回 false，绝不触达备用路由选择。
	resolverCalled := false
	svc := New(nil, Deps{
		Channels: ChannelDeps{
			ResolveLogicalModelSelectionExcluding: func(*gorm.DB, Actor, string, map[string]any, string, string, []string) (map[string]any, *channelsvc.RoutedModel, error) {
				resolverCalled = true
				return nil, nil, nil
			},
		},
	})
	switched, err := svc.trySwitchFailedTaskRoute(context.Background(), baseTask(map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"}), "owner-1", errors.New("upstream 429"))
	if switched || err != nil || resolverCalled {
		t.Fatalf("trySwitchFailedTaskRoute(finalize) = (%v, %v) resolverCalled=%v, want (false, nil, false)", switched, err, resolverCalled)
	}
}

func TestPrepareVideoDraftTaskRejectsNonBoolVideoDraftAndProviderOptionsBypass(t *testing.T) {
	store := openTestStore(t)
	actor := Actor{ID: "u-sec"}
	req := generationsvc.CreateTaskRequest{Type: "canvas_video", SourceID: "proj-sec"}

	// B-P0-1：非 bool 的 videoDraft（如嵌套对象）必须在准入入口直接返回 400，绝不静默放行。
	for _, bad := range []any{
		map[string]any{"taskId": "fake"},
		map[string]any{"create": true},
		"true",
		123,
	} {
		input := map[string]any{
			"mode":     "video",
			"metadata": map[string]any{"videoDraft": bad},
			"config":   map[string]any{"vquality": "1080p"},
		}
		_, _, err := prepareVideoDraftTask(store, actor, &req, input)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("prepareVideoDraftTask(videoDraft=%#v) err = %v, want 400 AppError", bad, err)
		}
	}

	// B-P0-2：普通请求经 metadata.providerOptions 注入 draft / draft_task_id 必须 400 拦截。
	for _, injected := range []map[string]any{
		{"draft_task_id": "cgt-xxx"},
		{"draft": true},
	} {
		input := map[string]any{
			"mode": "video",
			"metadata": map[string]any{
				"providerOptions": map[string]any{
					"volcengine-ark-seedance-25": injected,
				},
			},
			"config": map[string]any{"vquality": "720p"},
		}
		_, _, err := prepareVideoDraftTask(store, actor, &req, input)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("prepareVideoDraftTask(providerOptions=%#v) err = %v, want 400 AppError", injected, err)
		}
	}

	// B-P0-2 兜底：protocolRequestFromInput 深拷贝 providerOptions 且剥离 draft/draft_task_id。
	nested := map[string]any{"k": "v"}
	origOpts := map[string]any{
		"draft":         true,
		"draft_task_id": "cgt-bypass",
		"output_format": "mov",
		"nested":        nested,
	}
	built := protocolRequestFromInput(channelsvc.Input{
		Mode:   "video",
		Prompt: "普通视频",
		Metadata: map[string]any{
			"providerOptions": map[string]any{
				"volcengine-ark-seedance-25": origOpts,
			},
		},
		Config: channelsvc.Config{
			Model:         "doubao-seedance-2-5-260628",
			InterfaceType: "volcengine-ark-seedance-25",
			VQuality:      "720p",
		},
	})
	ns := built.ProviderOptions["volcengine-ark-seedance-25"]
	if _, hasDraft := ns["draft"]; hasDraft {
		t.Fatalf("protocolRequestFromInput leaked draft: %#v", ns)
	}
	if _, hasDraftTaskID := ns["draft_task_id"]; hasDraftTaskID {
		t.Fatalf("protocolRequestFromInput leaked draft_task_id: %#v", ns)
	}
	if ns["output_format"] != "mov" {
		t.Fatalf("valid providerOption dropped: %#v", ns)
	}
	ns["output_format"] = "mutated"
	ns["nested"].(map[string]any)["k"] = "mutated"
	if origOpts["output_format"] != "mov" || nested["k"] != "v" {
		t.Fatalf("protocolRequestFromInput mutated caller providerOptions: orig=%#v nested=%#v", origOpts, nested)
	}

	// B-P0-3：创建样片时即使旧 capabilityOptions 残留 vquality=1080p，也会被清除而不污染 480p 选路/价档。
	draftCreateInput := map[string]any{
		"mode":              "video",
		"metadata":          map[string]any{"videoDraft": true},
		"config":            map[string]any{"vquality": "480p"},
		"capabilityOptions": map[string]any{"vquality": "1080p", "size": "16:9", "videoSeconds": 5},
	}
	if _, _, err := prepareVideoDraftTask(store, actor, &req, draftCreateInput); err != nil {
		t.Fatalf("prepareVideoDraftTask(create draft) err = %v", err)
	}
	if _, exists := draftCreateInput["capabilityOptions"]; exists {
		t.Fatalf("draft creation must clear stale capabilityOptions: %#v", draftCreateInput["capabilityOptions"])
	}
	cfg := draftCreateInput["config"].(map[string]any)
	if cfg["vquality"] != "480p" || cfg["size"] != "16:9" || cfg["videoSeconds"] != 5 {
		t.Fatalf("draft creation config = %#v, want vquality=480p & preserved non-vquality options", cfg)
	}
}

// TestCreateTaskVideoDraftFinalizeDetectsConcurrentChannelModelMutationInTx 验证 B-P1-8：
// 事务外校验通过后，若 channel_models 在事务提交前发生并发变更（如协议发行版切换或被停用），
// 事务内 enqueueUnifiedGenerationTaskWithStore 经 tx 重查最新 channel_models 必须拦截并整体回滚。
func TestCreateTaskVideoDraftFinalizeDetectsConcurrentChannelModelMutationInTx(t *testing.T) {
	store := openTestStore(t)
	const providerID = "volcengine-ark-seedance-25"
	oldDigest := strings.Repeat("aa", 32)
	newDigest := strings.Repeat("bb", 32)
	registry := newProtocolPinRegistry(t, providerID, oldDigest, newDigest)

	userID := "u-toctou-" + uuid.NewString()[:8]
	projectID := "proj-toctou-" + uuid.NewString()[:8]
	sourceTaskID := "task_src_toctou_" + uuid.NewString()[:8]

	ch := channelsdto.ChannelRuntime{ID: "ch-toctou", Name: "Ark", BaseURL: "https://ark.example", APIKey: "sk-1", Enabled: true}
	connRef, err := protocolConnectionRef(&ch)
	if err != nil {
		t.Fatal(err)
	}
	originalRow := ChannelModel{
		ID: "cm-toctou-1", ChannelID: ch.ID, ModelKey: "doubao-seedance-2-5-260628", ProviderModelKey: "doubao-seedance-2-5-260628",
		Capability: "video", Protocol: providerID, ProtocolRelease: oldDigest, Enabled: true,
		PriceVersion: 1, CapabilityVersion: 1, CapabilityConfigJSON: `{"version":1}`,
	}
	mutatedRow := originalRow
	mutatedRow.ProtocolRelease = newDigest

	origBindingRaw, _ := json.Marshal(generationsvc.TaskProtocolBinding{
		PluginID: "pin-family", Version: "1.0.0", Digest: oldDigest, ProviderID: providerID,
		ChannelID: ch.ID, ChannelModelID: originalRow.ID, UpstreamModel: originalRow.ProviderModelKey,
		ProfileModel: originalRow.ProviderModelKey, Capability: "video", ConnectionRef: connRef,
	})
	srcInputRaw, _ := json.Marshal(map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"size": "16:9", "videoSeconds": "5", "vquality": "480p"},
	})
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
		ID: sourceTaskID, UserID: userID, ProjectID: projectID, Source: "canvas", Type: "canvas_video",
		Status: taskstate.TaskStatusSucceeded, Operation: "text_to_video", Provider: providerID, Model: originalRow.ModelKey,
		ChannelModelID: originalRow.ID, ProviderRequestID: "cgt-draft-toctou", ProtocolBindingJSON: string(origBindingRaw),
		InputJSON: string(srcInputRaw),
	}); err != nil {
		t.Fatal(err)
	}

	txReloadCalled := false
	svc := New(store, Deps{
		Settings: SettingsDeps{
			FeatureEnabled: func(_ *gorm.DB, _ string) (bool, error) { return false, nil },
		},
		Channels: ChannelDeps{
			GetModelChannel: func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
				return ch, id == ch.ID, nil
			},
			GetChannelModel: func(_ *gorm.DB, channelID, _ string) (ChannelModel, bool, error) {
				return originalRow, channelID == ch.ID, nil
			},
			GetChannelModelByID: func(_ *gorm.DB, id string) (ChannelModel, bool, error) {
				txReloadCalled = true
				return mutatedRow, id == originalRow.ID, nil
			},
			AttachChannelModelPriceTiers:        func(_ *gorm.DB, _ *ChannelModel) error { return nil },
			IsDeclarativeProtocol:               func(string) (bool, error) { return true, nil },
			ValidateTaskCapability:              func(*gorm.DB, map[string]any) error { return nil },
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) { return nil, nil },
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, _ func(string) (bool, error), _ Actor, input map[string]any, _, _ string) (map[string]any, error) {
				cfg := input["config"].(map[string]any)
				cfg["interfaceType"] = providerID
				cfg["protocolRelease"] = oldDigest
				cfg["priceRevision"] = int64(1)
				cfg["profileRevision"] = int64(1)
				cfg["providerModelKey"] = originalRow.ProviderModelKey
				return input, nil
			},
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})

	_, err = svc.CreateTask(context.Background(), Actor{ID: userID}, generationsvc.CreateTaskRequest{
		IdempotencyKey: "idem-finalize-toctou",
		Type:           "canvas_video",
		SourceID:       projectID,
		Prompt:         "升成片",
		Input: map[string]any{
			"mode":     "video",
			"metadata": map[string]any{"videoDraftSourceTaskId": sourceTaskID},
			"config":   map[string]any{"channelId": ch.ID, "model": originalRow.ModelKey, "vquality": "1080p"},
		},
	})
	if !txReloadCalled {
		t.Fatal("expected transactional reload via GetChannelModelByID during enqueue")
	}
	var modelErr *channelsvc.ModelError
	if !errors.As(err, &modelErr) || modelErr.Status != 400 {
		t.Fatalf("concurrent channel_model mutation err = %v, want 400 ModelError", err)
	}
	// 确认事务整体回滚，未产生新任务记录。
	var count int64
	if err := store.Table("tasks").Where("user_id = ? AND id <> ?", userID, sourceTaskID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected 0 created tasks after TOCTOU rollback, got %d", count)
	}
}
