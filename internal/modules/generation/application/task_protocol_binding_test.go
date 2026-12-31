package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/protocol"

	"github.com/google/uuid"
)

func TestWorkflowProtocolBindingStaysEmpty(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	raw, err := svc.captureTaskProtocolBinding(store, map[string]any{
		"config": map[string]any{"channelId": "ch", "interfaceType": "runninghub-workflow-image"},
	}, &ChannelModel{Protocol: "runninghub-workflow-image", Capability: "image", ChannelID: "ch"})
	if err != nil || raw != "" {
		t.Fatalf("workflow binding = %q, %v", raw, err)
	}
}

func TestEnqueueCapturesProtocolBinding(t *testing.T) {
	store := openTestStore(t)

	const providerID = "pin-video"
	oldDigest := strings.Repeat("ab", 32)
	newDigest := strings.Repeat("cd", 32)
	registry := newProtocolPinRegistry(t, providerID, oldDigest, newDigest)
	channelID := "pin-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	channel := channelsdto.ChannelRuntime{
		ID: channelID, Name: "pin", BaseURL: "https://pin.example/v1", APIKey: "pin-secret", Enabled: true,
	}
	row := ChannelModel{
		ID: uuid.NewString(), ChannelID: channel.ID, ModelKey: "pin-model", ProviderModelKey: "profile-pin",
		Capability: "video", Protocol: providerID, ProtocolRelease: oldDigest, Enabled: true,
		PriceVersion: 3, CapabilityVersion: 4, CapabilityConfigJSON: `{"version":1}`,
	}
	svc := New(store, Deps{
		Channels: ChannelDeps{
			GetModelChannel: func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
				return channel, id == channel.ID, nil
			},
		},
		Logs: LogDeps{
			LogUpstreamCall: func(context.Context, generationdto.TaskLogEntry) {},
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
			Pool:             testService(t, store).deps.Runtime.Pool,
		},
	})
	input := map[string]any{
		"mode":   "video",
		"prompt": "pin",
		"config": map[string]any{
			"channelId":        channel.ID,
			"model":            row.ModelKey,
			"interfaceType":    providerID,
			"protocolRelease":  oldDigest,
			"priceRevision":    row.PriceVersion,
			"profileRevision":  row.CapabilityVersion,
			"providerModelKey": "upstream-pin",
		},
	}
	task, err := svc.enqueueUnifiedGenerationTask(enqueueTaskInput{
		Actor: Actor{}, Req: generationsvc.CreateTaskRequest{Prompt: "pin", Type: "canvas_video"},
		TaskType: "canvas_video", Mode: "video", ModelKey: row.ModelKey,
		Channel: channel, Row: row, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(task.ProtocolBindingJSON) == "" {
		t.Fatal("enqueue left ProtocolBindingJSON empty")
	}
	stored, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || stored == nil || strings.TrimSpace(stored.ProtocolBindingJSON) == "" {
		t.Fatalf("stored binding missing: task=%v err=%v", stored, err)
	}
	var binding generationsvc.TaskProtocolBinding
	if err := json.Unmarshal([]byte(task.ProtocolBindingJSON), &binding); err != nil {
		t.Fatal(err)
	}
	if binding.Digest != oldDigest || binding.PluginID != "pin-family" || binding.ProviderID != providerID || binding.Version != "1.0.0" || binding.UpstreamModel != "upstream-pin" || binding.ProfileModel != "profile-pin" || binding.ChannelID != channel.ID || binding.ChannelModelID != row.ID {
		t.Fatalf("binding = %+v", binding)
	}

	loaded := channel
	item := row
	genInput := channelssvc.Input{Mode: "video", Config: channelssvc.Config{InterfaceType: providerID, Model: "client-model"}}
	pinned, _, err := svc.boundChannelModel(binding, &loaded, &item, &genInput)
	if err != nil {
		t.Fatal(err)
	}
	if !genInput.ProtocolPinned || genInput.ReleaseWithdrawn || genInput.Config.ProviderModelKey != "upstream-pin" || genInput.Config.Model != "upstream-pin" || item.ProviderModelKey != "profile-pin" || item.CapabilityConfigJSON != row.CapabilityConfigJSON {
		t.Fatalf("pinned input=%+v item=%+v", genInput, item)
	}
	adapter, ok := pinned.Get(providerID)
	if !ok || adapter.Metadata().Version != "1.0.0" || adapter.Metadata().ID != providerID {
		t.Fatalf("pinned release = %+v ok=%v", adapter, ok)
	}
	// 多 Key 池场景下，切换同渠道另一把 API Key 不得破坏 ConnectionRef 绑定（单 Key 粘性由 tasks.channel_key_id 独立保证）。
	loaded.APIKey = "replaced-secret"
	if _, _, err := svc.boundChannelModel(binding, &loaded, &item, &channelssvc.Input{}); err != nil {
		t.Fatalf("same-channel key rotation should keep binding valid: %v", err)
	}
	// 但更换渠道 BaseURL 属于连接目标变更，必须拒绝继续绑定原任务。
	loaded.BaseURL = "https://other-provider.example.com"
	if _, _, err := svc.boundChannelModel(binding, &loaded, &item, &channelssvc.Input{}); err == nil || !strings.Contains(err.Error(), "原任务") {
		t.Fatalf("changed baseURL still bound: %v", err)
	}
}

func newProtocolPinRegistry(t *testing.T, providerID, oldDigest, newDigest string) *protocol.Registry {
	t.Helper()
	registry, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	install := func(version, digest string, current bool) {
		t.Helper()
		adapter := protocolPinAdapter{meta: protocol.Metadata{
			ID: providerID, Version: version, Enabled: true, Execution: "declarative",
			Categories: []protocol.Capability{protocol.CapabilityVideo},
		}}
		if err := registry.RegisterRelease("pin-family", version, digest, current, true, []protocol.Adapter{adapter}, nil); err != nil {
			t.Fatal(err)
		}
	}
	install("1.0.0", oldDigest, false)
	install("2.0.0", newDigest, true)
	return registry
}

type protocolPinAdapter struct {
	meta protocol.Metadata
}

func (a protocolPinAdapter) Metadata() protocol.Metadata { return a.meta }

func (protocolPinAdapter) BuildCreate(context.Context, protocol.RequestContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}

func (protocolPinAdapter) ParseCreate(context.Context, []byte) (protocol.CreateResult, error) {
	return protocol.CreateResult{}, nil
}

func (protocolPinAdapter) BuildPoll(context.Context, protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}

func (protocolPinAdapter) ParsePoll(context.Context, protocol.PollContext, []byte) (protocol.PollResult, error) {
	return protocol.PollResult{}, nil
}

func (protocolPinAdapter) BuildCancel(context.Context, protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}
