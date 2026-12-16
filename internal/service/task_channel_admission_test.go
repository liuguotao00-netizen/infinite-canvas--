package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/config"
	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func TestResolveSystemChannelModelSelectionRebuildsAuthoritativeExecutionSpec(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "grok-image", profile, []model.ChannelModelPriceTier{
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

	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), input, "canvas_image", "")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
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
	profile := generation.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	profile.Image.Resolution = generation.ImageResolutionConfig{Supported: true, Values: []string{"1k", "2k"}, Default: "1k"}
	profile.Image.Quality = generation.ImageQualityConfig{Supported: true, Values: []string{"high", "max"}, Default: "high"}
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "openai-image", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "2k-max", `{"operation":"text_to_image","imageResolution":"2k","quality":"max"}`, "provider-2k-max", "fixed_request"),
	})

	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey, "imageResolution": "2k", "quality": "max", "size": "1:1"},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["priceTierId"] != wantTier(t, "2k-max") || cfg["imageResolution"] != "2k" || cfg["quality"] != "max" {
		t.Fatalf("resolved request = %#v, want exact 2k-max tier and independent options", cfg)
	}
}

func TestResolveSystemChannelModelSelectionMatchesMiniMax768PTier(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForProtocol("minimax-video", "video", "MiniMax-H3")
	profile.Video.Resolutions = []string{"768p", "1440p"}
	profile.Video.DefaultResolution = "768p"
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "video", "minimax-video", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-768p", `{"vquality":"768p"}`, "MiniMax-H3", "per_second"),
		newSelectionPriceTier(t, "tier-2k", `{"vquality":"1440p"}`, "MiniMax-H3", "per_second"),
	})

	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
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
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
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
	profile := generation.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	profile.Video.Resolutions = []string{"720p", "1440p"}
	profile.Video.DefaultResolution = "720p"
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "video", "gemini-veo", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-720", `{"vquality":"720p"}`, "veo", "per_second"),
		newSelectionPriceTier(t, "tier-1440", `{"vquality":"1440p"}`, "veo", "per_second"),
	})
	actor := admissionTestActor(t)
	base := map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey, "size": "16:9", "vquality": "720p"}
	rejectedDuration := map[string]any{"mode": "video", "config": map[string]any{}}
	for key, value := range base {
		rejectedDuration["config"].(map[string]any)[key] = value
	}
	rejectedDuration["config"].(map[string]any)["videoSeconds"] = "5"
	resolvedDuration, err := resolveSystemChannelModelSelection(actor, rejectedDuration, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v, want size admit to be the rejection", err)
	}
	resolvedDuration["operation"] = "text_to_video"
	if err := ValidateTaskCapability(resolvedDuration); err == nil {
		t.Fatal("duration 5 is outside the declared 4/6/8 list")
	}
	rejectedResolution := map[string]any{"mode": "video", "config": map[string]any{}}
	for key, value := range base {
		rejectedResolution["config"].(map[string]any)[key] = value
	}
	rejectedResolution["config"].(map[string]any)["videoSeconds"] = "6"
	rejectedResolution["config"].(map[string]any)["vquality"] = "2K"
	resolvedResolution, err := resolveSystemChannelModelSelection(actor, rejectedResolution, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v, want size admit to be the rejection", err)
	}
	resolvedResolution["operation"] = "text_to_video"
	if err := ValidateTaskCapability(resolvedResolution); err == nil {
		t.Fatal("2K must not match 1440p")
	}
}

func TestResolveSystemChannelModelSelectionPricesFixedVideoResolutionWithoutRewritingConfig(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	profile.Video.Resolutions = []string{"720p"}
	profile.Video.DefaultResolution = "720p"
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "video", "gemini-veo", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-720", `{"vquality":"720p"}`, "veo", "per_second"),
	})
	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
		"mode": "video",
		"config": map[string]any{
			"channelId": channel.ID, "model": channelModel.ModelKey,
			"size": "16:9", "videoSeconds": "6", "vquality": "1080p",
		},
	}, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
	}
	cfg := resolved["config"].(map[string]any)
	if cfg["vquality"] != "1080p" {
		t.Fatalf("resolve must not rewrite screen; vquality = %#v", cfg["vquality"])
	}
	if cfg["priceTierId"] != wantTier(t, "tier-720") {
		t.Fatalf("pricing intent should still select the single-tier price: %#v", cfg)
	}
	resolved["operation"] = "text_to_video"
	if err := ValidateTaskCapability(resolved); err != nil {
		t.Fatalf("ValidateTaskCapability() error = %v", err)
	}
	if cfg["vquality"] != "720p" {
		t.Fatalf("admit gate should rewrite to the contract resolution: %#v", cfg["vquality"])
	}
}

func TestResolveSystemChannelModelSelectionAppliesServerDefaults(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "grok-image", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-default", `{"operation":"text_to_image","imageResolution":"2k"}`, "provider-image-default", "fixed_request"),
	})

	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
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
	profile := generation.DefaultModelCapabilityConfigForProtocol("gemini-image", "image", "nano-banana-pro")
	profile.Image.Quality = generation.ImageQualityConfig{Supported: false, Default: "auto"}
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "gemini-image", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-any", `{}`, "provider-image", "fixed_request"),
	})

	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
		"mode": "image",
		"config": map[string]any{
			"channelId": channel.ID,
			"model":     channelModel.ModelKey,
			"quality":   "high",
			"size":      "16:9",
		},
	}, "canvas_image", "")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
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
	profile := generation.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "grok-image", profile, []model.ChannelModelPriceTier{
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
			resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), test.input, "canvas_image", "")
			if err != nil {
				return // admission may still reject pricing/config; capability hard-cut is Validate
			}
			if err := ValidateTaskCapability(resolved); err == nil {
				t.Fatal("ValidateTaskCapability() should reject a request outside the server capability contract")
			}
		})
	}

	videoProfile := generation.DefaultModelCapabilityConfigForProtocol("newapi", "video", "video-model")
	_, videoChannel, videoModel := createSystemChannelSelectionFixture(t, "video", "newapi", videoProfile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "video-tier", `{}`, "provider-video", "per_second"),
	})
	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
		"mode":   "video",
		"config": map[string]any{"channelId": videoChannel.ID, "model": videoModel.ModelKey, "videoSeconds": "5"},
	}, "canvas_video", "audio_to_video")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() unexpected error = %v", err)
	}
	// CreateTask 硬切：operation 写入 input 后再走 Validate 单入口。
	resolved["mode"] = "video"
	resolved["operation"] = "audio_to_video"
	if err := ValidateTaskCapability(resolved); err == nil {
		t.Fatal("ValidateTaskCapability() should reject an unsupported operation")
	}
}

func TestResolveSystemChannelModelSelectionRejectsCorruptCapabilityConfig(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForProtocol("grok-image", "image", "grok-image")
	db, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "grok-image", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-any", `{}`, "provider-image", "fixed_request"),
	})
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Update("capability_config_json", "{").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
		"mode":   "image",
		"config": map[string]any{"channelId": channel.ID, "model": channelModel.ModelKey},
	}, "canvas_image", ""); err == nil {
		t.Fatal("resolveSystemChannelModelSelection() should fail closed for corrupt persisted capability config")
	}
}

func TestResolveSystemChannelModelSelectionDoesNotFill1kWhenParametersDeclared(t *testing.T) {
	profile := generation.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	profile.Image.Parameters = []generation.ImageProtocolParameter{{
		Name: "size", Label: "画幅", Type: "string",
		Values: []any{"1024x1024", "1824x1024"}, Default: "1024x1024", Pricing: true,
	}}
	_, channel, channelModel := createSystemChannelSelectionFixture(t, "image", "openai-image", profile, []model.ChannelModelPriceTier{
		newSelectionPriceTier(t, "tier-size", `{"size":"1024x1024"}`, "provider-1k", "fixed_request"),
		newSelectionPriceTier(t, "tier-1k", `{"imageResolution":"1k"}`, "provider-fill", "fixed_request"),
	})
	resolved, err := resolveSystemChannelModelSelection(admissionTestActor(t), map[string]any{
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

func createSystemChannelSelectionFixture(t *testing.T, capability string, protocol string, profile *generation.ModelCapabilityConfig, tiers []model.ChannelModelPriceTier) (*gorm.DB, model.ModelChannel, model.ChannelModel) {
	t.Helper()
	db := openAdmissionTestDB(t)
	admissionTestActor(t)
	suffix := strings.ReplaceAll(t.Name(), "/", "_") + "-" + capability + "-" + protocol
	channel := model.ModelChannel{ID: "ch-" + suffix, Enabled: true, Name: "System Channel", APIFormat: "openai"}
	capabilityJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	channelModel := model.ChannelModel{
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
			selector := model.DecodeSKUSelector(tiers[index].SelectorJSON)
			_, key, keyErr := model.CanonicalSKUSelector(selector)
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

func newSelectionPriceTier(t *testing.T, id string, selector string, providerModelKey string, billingMode string) model.ChannelModelPriceTier {
	t.Helper()
	decoded := model.DecodeSKUSelector(selector)
	_, key, err := model.CanonicalSKUSelector(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(selector) == "" {
		selector = key
	}
	return model.ChannelModelPriceTier{
		ID: wantTier(t, id), SelectorJSON: selector, SelectorKey: key, Resolution: "*", ProviderModelKey: providerModelKey,
		BillingMode: billingMode, UnitPriceMicrocredits: 10, PriceConfigured: true, Enabled: true,
	}
}

func wantTier(t *testing.T, id string) string {
	t.Helper()
	return strings.ReplaceAll(t.Name(), "/", "_") + "-" + id
}

func TestQuoteInputNormalizesVideoOptionScalars(t *testing.T) {
	input := quoteInput(ModelRequestIntent{
		Capability: "video",
		Operation:  "text_to_video",
		Inputs:     map[string]int{"image": 0, "video": 0, "audio": 0},
		Options: map[string]any{
			"size":                 "1:1",
			"videoSeconds":         5,
			"vquality":             "720p",
			"videoGenerateAudio":   true,
			"videoWatermark":       false,
		},
	}, "Happywan")
	if _, err := generationInputFromTaskMap(input); err != nil {
		t.Fatalf("generationInputFromTaskMap() error = %v", err)
	}
	cfg, _ := input["config"].(map[string]any)
	if cfg["videoSeconds"] != "5" || cfg["videoGenerateAudio"] != "true" || cfg["videoWatermark"] != "false" {
		t.Fatalf("config = %#v", cfg)
	}
}

func openAdmissionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if config.Cfg.StorageDriver != "sqlite" || !strings.Contains(config.Cfg.DatabaseDSN, "admission-tests") {
		config.Cfg.StorageDriver = "sqlite"
		config.Cfg.DatabaseDSN = "file:admission-tests?mode=memory&cache=shared"
	}
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func admissionTestActor(t *testing.T) model.AuthUser {
	t.Helper()
	db := openAdmissionTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := model.User{ID: "admission-admin", Username: "admission-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := db.Where("id = ?", user.ID).FirstOrCreate(&user).Error; err != nil {
		t.Fatal(err)
	}
	return model.AuthUser{ID: user.ID, Role: model.UserRoleAdmin}
}
