package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

func TestWorkflowProtocolBindingStaysEmpty(t *testing.T) {
	raw, err := captureTaskProtocolBinding(map[string]any{
		"config": map[string]any{"channelId": "ch", "interfaceType": "runninghub-workflow-image"},
	}, &model.ChannelModel{Protocol: "runninghub-workflow-image", Capability: "image", ChannelID: "ch"})
	if err != nil || raw != "" {
		t.Fatalf("workflow binding = %q, %v", raw, err)
	}
}

func TestEnqueueCapturesProtocolBinding(t *testing.T) {
	previous := overrideProtocolRegistry
	t.Cleanup(func() { overrideProtocolRegistry = previous })
	const providerID = "pin-video"
	oldDigest := strings.Repeat("ab", 32)
	newDigest := strings.Repeat("cd", 32)
	registry := newProtocolPinRegistry(t, providerID, oldDigest, newDigest)
	setProtocolRegistryForTest(registry)

	db := openAdmissionTestDB(t)
	channelID := "pin-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	channel := model.ModelChannel{
		ID: channelID, Name: "pin", BaseURL: "https://pin.example/v1", APIKey: "pin-secret", Enabled: true,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	row := model.ChannelModel{
		ID: uuid.NewString(), ChannelID: channel.ID, ModelKey: "pin-model", ProviderModelKey: "profile-pin",
		Capability: "video", Protocol: providerID, ProtocolRelease: oldDigest, Enabled: true,
		PriceVersion: 3, CapabilityVersion: 4, CapabilityConfigJSON: `{"version":1}`,
	}
	input := map[string]any{
		"mode":   "video",
		"prompt": "pin",
		"config": map[string]any{
			"channelId":        channel.ID,
			"model":            row.ModelKey,
			"channelModelKey":  row.ModelKey,
			"interfaceType":    providerID,
			"protocolRelease":  oldDigest,
			"priceRevision":    row.PriceVersion,
			"profileRevision":  row.CapabilityVersion,
			"providerModelKey": "upstream-pin",
		},
	}
	task, err := enqueueUnifiedGenerationTask(enqueueUnifiedTaskInput{
		Actor: model.AuthUser{}, Req: CreateTaskRequest{Prompt: "pin", Type: "canvas_video"},
		TaskType: "canvas_video", Mode: "video", ModelKey: row.ModelKey,
		Channel: channel, Row: row, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(task.ProtocolBindingJSON) == "" {
		t.Fatal("enqueue left ProtocolBindingJSON empty")
	}
	stored, err := repository.GetTask(task.ID)
	if err != nil || stored == nil || strings.TrimSpace(stored.ProtocolBindingJSON) == "" {
		t.Fatalf("stored binding missing: task=%v err=%v", stored, err)
	}
	var binding taskProtocolBinding
	if err := json.Unmarshal([]byte(task.ProtocolBindingJSON), &binding); err != nil {
		t.Fatal(err)
	}
	if binding.Digest != oldDigest || binding.PluginID != "pin-family" || binding.ProviderID != providerID || binding.Version != "1.0.0" || binding.UpstreamModel != "upstream-pin" || binding.ProfileModel != "profile-pin" || binding.ChannelID != channel.ID || binding.ChannelModelID != row.ID {
		t.Fatalf("binding = %+v", binding)
	}

	loaded, found, err := repository.GetModelChannel(channel.ID)
	if err != nil || !found {
		t.Fatalf("channel: found=%v err=%v", found, err)
	}
	item := row
	genInput := generation.Input{Mode: "video", Config: generation.Config{InterfaceType: providerID, Model: "client-model"}}
	pinned, _, err := boundChannelModel(binding, &loaded, &item, &genInput)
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
	loaded.APIKey = "replaced-secret"
	if _, _, err := boundChannelModel(binding, &loaded, &item, &generation.Input{}); err == nil || !strings.Contains(err.Error(), "原任务") {
		t.Fatalf("changed credential still bound: %v", err)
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
