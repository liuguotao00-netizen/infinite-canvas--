package bootstrap

import (
	"archive/zip"
	"bytes"
	channelsservice "mfncanvas/internal/modules/channels/service"

	channelsmodel "mfncanvas/internal/modules/channels/model"

	"encoding/json"
	"fmt"
	"hash/fnv"
	pricevalue "mfncanvas/internal/shared/pricing"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/testutil/protocoltest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestResolveSystemChannelModelSelectionRebuildsAuthoritativeExecutionSpec(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "grok-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-1k", `{"operation":"text_to_image","imageResolution":"1k"}`, "provider-image-1k", "fixed_request"),
		newSelectionPriceTier(t, "tier-2k", `{"operation":"text_to_image","imageResolution":"2k"}`, "provider-image-2k", "fixed_request"),
	})

	input := map[string]any{
		"mode": "image",
		"config": map[string]any{
			"channelId":        channel.ID,
			"model":            channelModel.ModelKey,
			"quality":          "2k",
			"priceTierId":      "client-tier",
			"providerModelKey": "client-provider-model",
			"interfaceType":    "runninghub-workflow-image",
			"apiFormat":        "client-format",
			"baseUrl":          "https://attacker.invalid/v1",
			"apiKey":           "client-api-key",
			"secretKey":        "client-secret",
			"headers":          []any{map[string]any{"name": "Authorization", "value": "client-token"}},
			"capabilityConfig": map[string]any{"image": map[string]any{"maxOutputs": 99}},
		},
		"capabilityOptions": map[string]any{"imageResolution": "1k", "size": "1:1"},
	}

	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), input, "canvas_image", "")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	for _, forbidden := range []string{"baseUrl", "apiKey", "secretKey", "headers", "capabilityConfig"} {
		if _, exists := cfg[forbidden]; exists {
			t.Fatalf("config[%q] must be removed from a system-channel request: %#v", forbidden, cfg[forbidden])
		}
	}
	if got := cfg["imageResolution"]; got != "1k" {
		t.Fatalf("imageResolution = %#v, want capabilityOptions value 1k", got)
	}
	if got := cfg["priceTierId"]; got != wantTier(t, "tier-1k") {
		t.Fatalf("priceTierId = %#v, want server-selected tier-1k", got)
	}
	if got := cfg["providerModelKey"]; got != "provider-image-1k" {
		t.Fatalf("providerModelKey = %#v, want server-selected provider-image-1k", got)
	}
	if got := cfg["interfaceType"]; got != "grok-image" {
		t.Fatalf("interfaceType = %#v, want grok-image", got)
	}
	if got := cfg["apiFormat"]; got != "openai" {
		t.Fatalf("apiFormat = %#v, want openai", got)
	}
}

func TestResolveSystemChannelModelSelectionPricesImageResolutionAndQualityIndependently(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	profile.Image.Resolution = channelsservice.ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "1k"}
	profile.Image.Quality = channelsservice.ImageQualityConfig{Supported: true, Values: []string{"high", "max"}, Default: "high"}
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "openai-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "2k-max", `{"operation":"text_to_image","imageResolution":"2k","quality":"max"}`, "provider-2k-max", "fixed_request"),
	})

	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey, "imageResolution": "2k", "quality": "max", "size": "1:1"},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["priceTierId"] != wantTier(t, "2k-max") || cfg["imageResolution"] != "2k" || cfg["quality"] != "max" {
		t.Fatalf("resolved request = %#v, want exact 2k-max tier and independent options", cfg)
	}
}

func TestResolveSystemChannelModelSelectionMatchesMiniMax768PTier(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("minimax-video", "video", "MiniMax-H3")
	profile.Video.Resolutions = []string{"768p", "1440p"}
	profile.Video.DefaultResolution = "768p"
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "video", "minimax-video", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-768p", `{"vquality":"768p"}`, "MiniMax-H3", "per_second"),
		newSelectionPriceTier(t, "tier-2k", `{"vquality":"1440p"}`, "MiniMax-H3", "per_second"),
	})

	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode":            "video",
		"referenceImages": []any{map[string]any{"storageKey": "resource:test"}},
		"config": map[string]any{
			"channelId":    channel.ID,
			"model":        channelModel.ModelKey,
			"vquality":     "768",
			"videoSeconds": "15",
		},
	}, "canvas_video", "image_to_video")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["priceTierId"] != wantTier(t, "tier-768p") {
		t.Fatalf("priceTierId = %#v, want tier-768p", cfg["priceTierId"])
	}
	if cfg["vquality"] != "768" {
		t.Fatalf("execution vquality = %#v, want original provider-facing value 768", cfg["vquality"])
	}
}

func TestResolveSystemChannelModelSelectionRejectsUndeclaredVideoDurationAndResolutionAlias(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	profile.Video.Resolutions = []string{"720p", "1440p"}
	profile.Video.DefaultResolution = "720p"
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "video", "gemini-veo", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-720", `{"vquality":"720p"}`, "veo", "per_second"),
		newSelectionPriceTier(t, "tier-1440", `{"vquality":"1440p"}`, "veo", "per_second"),
	})
	actor := admissionTestActor(store, t)
	base := map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey, "size": "16:9", "vquality": "720p"}
	rejectedDuration := map[string]any{"mode": "video", "config": map[string]any{}}
	for key, value := range base {
		rejectedDuration["config"].(map[string]any)[key] = value
	}
	rejectedDuration["config"].(map[string]any)["videoSeconds"] = "5"
	resolvedDuration, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(actor), rejectedDuration, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v, want size admit to be the rejection", err)
	}
	resolvedDuration["operation"] = "text_to_video"
	if err := env.generation.ValidateTaskCapability(store, resolvedDuration); err == nil {
		t.Fatal("duration 5 is outside the declared 4/6/8 list")
	}
	rejectedResolution := map[string]any{"mode": "video", "config": map[string]any{}}
	for key, value := range base {
		rejectedResolution["config"].(map[string]any)[key] = value
	}
	rejectedResolution["config"].(map[string]any)["videoSeconds"] = "6"
	rejectedResolution["config"].(map[string]any)["vquality"] = "2K"
	resolvedResolution, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(actor), rejectedResolution, "canvas_video", "text_to_video")
	if err == nil {
		resolvedResolution["operation"] = "text_to_video"
		if err := env.generation.ValidateTaskCapability(store, resolvedResolution); err == nil {
			t.Fatal("2K must not match 1440p")
		}
	}
}

func TestResolveSystemChannelModelSelectionPricesFixedVideoResolutionWithoutRewritingConfig(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	profile.Video.Resolutions = []string{"720p"}
	profile.Video.DefaultResolution = "720p"
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "video", "gemini-veo", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-720", `{"vquality":"720p"}`, "veo", "per_second"),
	})
	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode": "video",
		"config": map[string]any{
			"channelId": channel.ID, "model": channelModel.ModelKey,
			"size": "16:9", "videoSeconds": "6", "vquality": "1080p",
		},
	}, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["vquality"] != "1080p" {
		t.Fatalf("resolve must not rewrite screen; vquality = %#v", cfg["vquality"])
	}
	if cfg["priceTierId"] != wantTier(t, "tier-720") {
		t.Fatalf("pricing intent should still select the single-tier price: %#v", cfg)
	}
	resolved["operation"] = "text_to_video"
	if err := env.generation.ValidateTaskCapability(store, resolved); err != nil {
		t.Fatalf("svc.ValidateTaskCapability() error = %v", err)
	}
	if cfg["vquality"] != "720p" {
		t.Fatalf("admit gate should rewrite to the contract resolution: %#v", cfg["vquality"])
	}
}

func TestResolveSystemChannelModelSelectionAppliesServerDefaults(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "grok-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-default", `{"operation":"text_to_image","imageResolution":"2k"}`, "provider-image-default", "fixed_request"),
	})

	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["size"] != "1:1" || cfg["imageResolution"] != "2k" || cfg["count"] != "1" {
		t.Fatalf("server defaults were not applied: %#v", cfg)
	}
	if cfg["priceTierId"] != wantTier(t, "tier-default") || cfg["providerModelKey"] != "provider-image-default" {
		t.Fatalf("server price selection was not persisted: %#v", cfg)
	}
}

func TestResolveSystemChannelModelSelectionIgnoresStaleQualityWhenQualityIsUnsupported(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("gemini-image", "image", "nano-banana-pro")
	profile.Image.Quality = channelsservice.ImageQualityConfig{Supported: false, Default: "auto"}
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "gemini-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-any", `{}`, "provider-image", "fixed_request"),
	})

	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode": "image",
		"config": map[string]any{
			"channelId": channel.ID,
			"model":     channelModel.ModelKey,
			"quality":   "high",
			"size":      "16:9",
		},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() error = %v", err)
	}
	options, ok := resolved["capabilityOptions"].(map[string]any)
	if !ok {
		t.Fatalf("capabilityOptions = %#v, want object", resolved["capabilityOptions"])
	}
	if _, exists := options["quality"]; exists {
		t.Fatalf("stale unsupported quality must not enter capabilityOptions: %#v", options)
	}
}

func TestResolveSystemChannelModelSelectionRejectsUnsupportedRequest(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "grok-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-any", `{}`, "provider-image", "fixed_request"),
	})

	tests := []struct {
		name  string
		input map[string]any
	}{
		{
			name: "too many reference images",
			input: map[string]any{
				"mode": "image", "referenceImages": []any{"a", "b"},
				"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
			},
		},
		{
			name: "unsupported imageResolution",
			input: map[string]any{
				"mode": "image", "config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
				"capabilityOptions": map[string]any{"imageResolution": "4k", "size": "1:1"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), test.input, "canvas_image", "")
			if err != nil {
				return // admission may still reject pricing/config; capability hard-cut is Validate
			}
			if err := env.generation.ValidateTaskCapability(store, resolved); err == nil {
				t.Fatal("svc.ValidateTaskCapability() should reject a request outside the server capability contract")
			}
		})
	}

	videoProfile := channelsservice.DefaultModelCapabilityConfigForProtocol("newapi", "video", "video-model")
	_, videoChannel, videoModel := createSystemChannelSelectionFixture(store, t, "video", "newapi", videoProfile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "video-tier", `{}`, "provider-video", "per_second"),
	})
	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode":   "video",
		"config": map[string]any{"channelId": videoChannel.ID, "model": videoModel.ModelKey, "videoSeconds": "5"},
	}, "canvas_video", "audio_to_video")
	if err != nil {
		t.Fatalf("svc.resolveSystemChannelModelSelection() unexpected error = %v", err)
	}
	// CreateTask 硬切：operation 写入 input 后再走 Validate 单入口。
	resolved["mode"] = "video"
	resolved["operation"] = "audio_to_video"
	if err := env.generation.ValidateTaskCapability(store, resolved); err == nil {
		t.Fatal("svc.ValidateTaskCapability() should reject an unsupported operation")
	}
}

func TestResolveSystemChannelModelSelectionRejectsCorruptCapabilityConfig(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	db, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "grok-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-any", `{}`, "provider-image", "fixed_request"),
	})
	if err := db.Model(&channelsmodel.ChannelModel{}).Where("id = ?", channelModel.ID).Update("capability_config_json", "{").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
	}, "canvas_image", ""); err == nil {
		t.Fatal("svc.resolveSystemChannelModelSelection() should fail closed for corrupt persisted capability config")
	}
}

func TestResolveSystemChannelModelSelectionDoesNotFill1kWhenParametersDeclared(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	profile.Image.Parameters = []channelsservice.ImageProtocolParameter{{
		Name: "size", Label: "画幅", Type: "string",
		Values: []any{"1024x1024", "1824x1024"}, Default: "1024x1024", Pricing: true,
	}}
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "image", "openai-image", profile, []channelsmodel.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-size", `{"size":"1024x1024"}`, "provider-1k", "fixed_request"),
		newSelectionPriceTier(t, "tier-1k", `{"imageResolution":"1k"}`, "provider-fill", "fixed_request"),
	})
	resolved, err := env.channels.ResolveSystemChannelModelSelection(store, bundledAdmissionCheck(), generationBootstrapActor(admissionTestActor(store, t)), map[string]any{
		"mode": "image",
		"config": map[string]any{
			"channelId": channel.ID, "model": channelModel.ModelKey,
			"imageParameters": map[string]any{"size": "1024x1024"},
		},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("resolve error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["priceTierId"] != wantTier(t, "tier-size") {
		t.Fatalf("parameters present must not fill 1k; priceTierId = %#v", cfg["priceTierId"])
	}
}

func createSystemChannelSelectionFixture(store *gorm.DB, t *testing.T, capability string, protocol string, profile *channelsservice.ModelCapabilityConfig, tiers []channelsmodel.ChannelModelPriceTier) (*gorm.DB, channelsmodel.ModelChannel, channelsmodel.ChannelModel) {
	t.Helper()
	db := openAdmissionTestDB(store, t)
	admissionTestActor(store, t)
	suffix := shortAdmissionID("s", strings.ReplaceAll(t.Name(), "/", "_")+"-"+capability+"-"+protocol)
	channel := channelsmodel.ModelChannel{ID: "ch-" + suffix, Enabled: true, Name: "System Channel", APIFormat: "openai"}
	capabilityJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	channelModel := channelsmodel.ChannelModel{
		ID: "cm-" + suffix, ChannelID: channel.ID, ModelKey: capability + "-model", ProviderModelKey: "provider-default",
		Capability: capability, Protocol: protocol, Enabled: true, CapabilityConfigJSON: string(capabilityJSON), PriceConfigured: true,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&channelModel).Error; err != nil {
		t.Fatal(err)
	}
	for index := range tiers {
		tiers[index].ChannelModelID = channelModel.ID
		if strings.TrimSpace(tiers[index].SelectorKey) == "" {
			selector := pricevalue.DecodeSKUSelector(tiers[index].SelectorJSON)
			_, key, keyErr := pricevalue.CanonicalSKUSelector(selector)
			if keyErr != nil {
				t.Fatal(keyErr)
			}
			tiers[index].SelectorKey = key
			if strings.TrimSpace(tiers[index].SelectorJSON) == "" {
				tiers[index].SelectorJSON = key
			}
		}
		if err := db.Create(&tiers[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db, channel, channelModel
}

func newSelectionPriceTier(t *testing.T, id string, selector string, providerModelKey string, billingMode string) channelsmodel.ChannelModelPriceTier {
	t.Helper()
	decoded := pricevalue.DecodeSKUSelector(selector)
	_, key, err := pricevalue.CanonicalSKUSelector(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(selector) == "" {
		selector = key
	}
	return channelsmodel.ChannelModelPriceTier{
		ID: wantTier(t, id), SelectorJSON: selector, SelectorKey: key, Resolution: "*", ProviderModelKey: providerModelKey,
		BillingMode: billingMode, UnitPriceMicrocredits: 10, PriceConfigured: true, Enabled: true,
	}
}

func shortAdmissionID(prefix, raw string) string {
	if len(raw) <= 56 {
		return raw
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(raw))
	return fmt.Sprintf("%s_%016x", prefix, h.Sum64())
}

func wantTier(t *testing.T, id string) string {
	t.Helper()
	return shortAdmissionID("tier", strings.ReplaceAll(t.Name(), "/", "_")+"-"+id)
}

func openAdmissionTestDB(store *gorm.DB, t *testing.T) *gorm.DB {
	t.Helper()
	return store
}

func admissionTestActor(store *gorm.DB, t *testing.T) usersdto.AuthUser {
	t.Helper()
	db := openAdmissionTestDB(store, t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{ID: "admission-admin", Username: "admission-admin", Role: usersdto.UserRoleAdmin, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := db.Where("id = ?", user.ID).FirstOrCreate(&user).Error; err != nil {
		t.Fatal(err)
	}
	return usersdto.AuthUser{ID: user.ID, Role: usersdto.UserRoleAdmin}
}

func bundledAdmissionCheck() func(string) (bool, error) {
	registry := protocoltest.LoadBundledOfficialRegistryForTest()
	return func(id string) (bool, error) { _, ok := registry.Resolve(id); return ok, nil }
}

func TestValidateTaskCapabilityAudioAndMissingChannel(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	profile := channelsservice.DefaultModelCapabilityConfigForProtocol("openai-audio", "audio", "tts-1")
	_, channel, channelModel := createSystemChannelSelectionFixture(store, t, "audio", "openai-audio", profile, nil)
	if err := env.generation.ValidateTaskCapability(store, map[string]any{
		"mode": "audio", "prompt": "hello",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
	}); err != nil {
		t.Fatalf("audio task validation failed: %v", err)
	}
	if err := env.generation.ValidateTaskCapability(store, map[string]any{
		"mode": "audio", "config": map[string]any{"channelId": "missing", "model": "x"},
	}); err == nil {
		t.Fatal("missing channel model must fail validation")
	}
}

func TestResolveSystemChannelModelSelectionBindableProtocolsVideoDrafts(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	const pluginID = "bootstrap-video-draft-test"
	const providerID = "bootstrap-video-draft-provider"
	manifest := `{
		"apiVersion": "yingce.plugin/v2",
		"id": "` + pluginID + `",
		"version": "1.0.0",
		"name": "Bootstrap 视频样片测试",
		"author": "test",
		"contributes": {
			"providers": [{
				"id": "` + providerID + `",
				"label": "Bootstrap 样片协议",
				"capabilities": ["video"],
				"scopes": ["admin.system-channel", "canvas"],
				"videoDrafts": {
					"demo-seedance": {
						"resolution": "480p",
						"finalResolutions": ["720p", "1080p"],
						"referenceOnly": true
					}
				},
				"create": {"method": "POST", "path": "/v1/videos"},
				"response": {"taskIdPaths": ["id"]}
			}]
		}
	}`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	plan, _, err := env.center.StageInstall(buf.Bytes(), "bootstrap-video-draft.yingce-plugin")
	if err != nil {
		t.Fatalf("StageInstall error = %v", err)
	}
	if _, _, err := env.center.CommitPlan(plan); err != nil {
		t.Fatalf("CommitPlan(install) error = %v", err)
	}
	env.center.CleanupCommittedPlan(plan)

	items, err := env.channels.ListChannelModelBindableProtocols("video")
	if err != nil {
		t.Fatalf("ListChannelModelBindableProtocols(video) error = %v", err)
	}
	for _, item := range items {
		if item.ProviderID != providerID {
			continue
		}
		draft, ok := item.VideoDrafts["demo-seedance"]
		if !ok || draft.Resolution != "480p" || !draft.ReferenceOnly || len(draft.FinalResolutions) != 2 {
			t.Fatalf("bootstrap bindable-protocols VideoDrafts = %#v", item.VideoDrafts)
		}
		return
	}
	t.Fatalf("bootstrap bindable-protocols missing installed provider %s, got %#v", providerID, items)
}
