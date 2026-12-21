package service

import (
	"encoding/json"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	"mfncanvas/internal/platform/database"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

func TestRuntimeChannelProjectsAllRuntimeFieldsIncludingBridgeID(t *testing.T) {
	store := database.OpenTestDB(t)
	repo := channelsrepository.NewStore(store)
	transport := &mediaconfig.ReferenceMediaTransport{Image: "url", Video: "base64"}
	encoded, _ := json.Marshal(transport)
	channel := channelsdto.ModelChannel{
		ID: "ch-runtime", Name: "Comfy渠道", BaseURL: "https://example.com", APIKey: "secret-key",
		UploadAPIKey: "upload-key", Models: []string{"m1", "m2"}, BridgeID: "bridge-runtime-1",
		RetiredModelsJSON: `["old-model"]`, Timeout: 120, Enabled: true, Remark: "备注",
		MediaTransportJSON: string(encoded),
	}
	if err := repo.UpsertModelChannel(channel); err != nil {
		t.Fatal(err)
	}
	runtime, found, err := RuntimeChannel(store, channel.ID)
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if runtime.ID != "ch-runtime" || runtime.BridgeID != "bridge-runtime-1" || runtime.APIKey != "secret-key" || runtime.UploadAPIKey != "upload-key" {
		t.Fatalf("runtime projection incomplete: %+v", runtime)
	}
	if len(runtime.Models) != 2 || len(runtime.RetiredModels) != 1 || runtime.RetiredModels[0] != "old-model" {
		t.Fatalf("models projection: %+v", runtime)
	}
	if runtime.MediaTransport == nil || runtime.MediaTransport.Image != "url" || runtime.MediaTransport.Video != "base64" {
		t.Fatalf("media transport projection: %+v", runtime.MediaTransport)
	}
	if runtime.Timeout != 120 || !runtime.Enabled || runtime.Remark != "备注" {
		t.Fatalf("runtime fields: %+v", runtime)
	}
	// 密钥字段不得 json 序列化。
	raw, _ := json.Marshal(runtime)
	if string(raw) == "" || containsAny(string(raw), "secret-key", "upload-key") {
		t.Fatalf("runtime serialized secrets: %s", raw)
	}
	all, err := ListRuntimeChannels(store)
	if err != nil || len(all) != 1 || all[0].BridgeID != "bridge-runtime-1" {
		t.Fatalf("list runtime channels=%+v err=%v", all, err)
	}
}

func TestEnabledModelKeysByCapabilityFiltersDisabled(t *testing.T) {
	store := database.OpenTestDB(t)
	repo := channelsrepository.NewStore(store)
	for _, channel := range []channelsdto.ModelChannel{
		{ID: "c1", Name: "启用渠道", BaseURL: "https://a.example", Enabled: true},
		{ID: "c2", Name: "停用渠道", BaseURL: "https://b.example", Enabled: false},
	} {
		if err := repo.UpsertModelChannel(channel); err != nil {
			t.Fatal(err)
		}
	}
	rows := []channelsdto.ChannelModel{
		{ID: "cm-text", ChannelID: "c1", ModelKey: "m-text", ProviderModelKey: "m-text", DisplayName: "文本", Capability: "text", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request"},
		{ID: "cm-image", ChannelID: "c1", ModelKey: "m-image", ProviderModelKey: "m-image", DisplayName: "图片", Capability: "image", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request"},
		{ID: "cm-text-off", ChannelID: "c1", ModelKey: "m-text-off", ProviderModelKey: "m-text-off", DisplayName: "停用文本", Capability: "text", Enabled: false, PriceCurrency: "credits", BillingMode: "fixed_request"},
		{ID: "cm-channel-off", ChannelID: "c2", ModelKey: "m-channel-off", ProviderModelKey: "m-channel-off", DisplayName: "停用渠道文本", Capability: "text", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request"},
	}
	for _, row := range rows {
		if err := store.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	models, err := EnabledModelKeysByCapability(store, "text")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0] != "m-text" {
		t.Fatalf("enabled text models = %#v", models)
	}
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && len(value) >= len(needle) && indexOf(value, needle) >= 0 {
			return true
		}
	}
	return false
}

func indexOf(value, needle string) int {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
