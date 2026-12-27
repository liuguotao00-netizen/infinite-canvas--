package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminhandler "mfncanvas/internal/modules/admin/handler"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func adminChannelModelHTTPEndpoints(channelsApp channelsapp.Service) adminhandler.Endpoints {
	actor := adminhandler.AuthUser{ID: "lp-admin", Username: "lp-admin", Role: "admin"}
	return adminhandler.Endpoints{
		UserFromContext: func(context.Context) (adminhandler.AuthUser, bool) { return actor, true },
		AdminChannelModelsUseCases: adminhandler.AdminChannelModelsUseCases{
			AdminGetChannelModel:    channelsApp.AdminGetChannelModel,
			AdminCreateChannelModel: channelsApp.AdminCreateChannelModel,
			AdminPatchChannelModel:  channelsApp.AdminPatchChannelModel,
		},
	}
}

type adminEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type adminChannelModelDetailJSON struct {
	ID               string                      `json:"id"`
	ModelKey         string                      `json:"modelKey"`
	DisplayName      string                      `json:"displayName"`
	PriceCurrency    string                      `json:"priceCurrency"`
	BillingMode      string                      `json:"billingMode"`
	PriceVersion     int64                       `json:"priceVersion"`
	CapabilityConfig map[string]any              `json:"capabilityConfig"`
	PriceTiers       []adminChannelPriceTierJSON `json:"priceTiers"`
}

type adminChannelPriceTierJSON struct {
	ID                     string            `json:"id"`
	Name                   string            `json:"name"`
	Selector               map[string]string `json:"selector"`
	TokenPriceRulesEnabled bool              `json:"tokenPriceRulesEnabled"`
	TokenPriceRules        []map[string]any  `json:"tokenPriceRules"`
	ImagePricing           map[string]any    `json:"imagePricing"`
	UnitPriceMicrocredits  int64             `json:"unitPriceMicrocredits"`
}

func decodeAdminEnvelope(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int) adminEnvelope {
	t.Helper()
	if recorder.Code != wantStatus {
		t.Fatalf("HTTP status = %d, want %d body=%s", recorder.Code, wantStatus, recorder.Body.String())
	}
	var envelope adminEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode envelope: %v body=%s", err, recorder.Body.String())
	}
	if wantStatus == http.StatusOK && envelope.Code != 0 {
		t.Fatalf("envelope code = %d msg=%s body=%s", envelope.Code, envelope.Msg, recorder.Body.String())
	}
	if wantStatus != http.StatusOK && envelope.Code != 1 {
		t.Fatalf("error envelope code = %d body=%s", envelope.Code, recorder.Body.String())
	}
	return envelope
}

func channelModelRequest(t *testing.T, method, target string, input any) *http.Request {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func decodeAdminModelDetail(t *testing.T, envelope adminEnvelope) adminChannelModelDetailJSON {
	t.Helper()
	var detail adminChannelModelDetailJSON
	if err := json.Unmarshal(envelope.Data, &detail); err != nil {
		t.Fatalf("decode detail: %v data=%s", err, string(envelope.Data))
	}
	return detail
}

func TestAdminChannelModelHTTPContractSaveReadbackResave(t *testing.T) {
	fixture := newLogicalPricingFixture(t)
	endpoints := adminChannelModelHTTPEndpoints(fixture.env.channels)
	store := fixture.env.store

	// 1. 图片模型：responseFormat 对象合同 + 币种 USD + 二次保存保持对象合同。
	imageProfile := channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	imageProfile.Image.ResponseFormat = channelssvc.ParameterSupport{Supported: true, Default: "b64_json"}
	imageProfileRaw, err := json.Marshal(imageProfile)
	if err != nil {
		t.Fatal(err)
	}
	imageInput := channelssvc.AdminChannelModelSaveInput{
		ModelKey: "contract-image", ProviderModelKey: "gpt-image-2", DisplayName: "契约图片",
		Capability: "image", Protocol: "openai-image", Enabled: true,
		PriceCurrency: "USD", BillingMode: "image_usage", CapabilityConfig: imageProfileRaw,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			Name: "图片用量", BillingMode: "image_usage", Enabled: true, PriceConfigured: true,
			ImagePricing: &pricevalue.ImagePricing{
				InputPriceMicrocredits: 500_000, FreeInputImages: 1,
				OutputTiers: []pricevalue.ImagePriceTier{
					{MaxPixels: 1024 * 1024, UnitPriceMicrocredits: 2_000_000},
					{MaxPixels: 0, UnitPriceMicrocredits: 4_000_000},
				},
			},
		}},
	}
	rec := httptest.NewRecorder()
	endpoints.AdminCreateChannelModel(rec, channelModelRequest(t, http.MethodPost, "/api/admin/channels/lp-ch-a/models", imageInput), "lp-ch-a")
	createdImage := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	imageResponseFormat := createdImage.CapabilityConfig["image"].(map[string]any)["responseFormat"]
	formatMap, ok := imageResponseFormat.(map[string]any)
	if !ok || formatMap["supported"] != true || formatMap["default"] != "b64_json" {
		t.Fatalf("image responseFormat must round-trip as object, got %#v", imageResponseFormat)
	}
	if createdImage.PriceCurrency != "USD" || len(createdImage.PriceTiers) != 1 || createdImage.PriceTiers[0].ImagePricing == nil {
		t.Fatalf("created image detail = %#v", createdImage)
	}
	// 二次保存（改名 + 调整输入价）后 responseFormat 对象合同与币种不得丢失。
	imageInput.DisplayName = "契约图片二"
	secondImage := imageInput
	secondImage.PriceTiers = append([]channelssvc.AdminChannelModelPriceTierInput(nil), imageInput.PriceTiers...)
	secondImage.PriceTiers[0].ImagePricing = &pricevalue.ImagePricing{
		InputPriceMicrocredits: 600_000, FreeInputImages: 1,
		OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 0, UnitPriceMicrocredits: 3_000_000}},
	}
	rec = httptest.NewRecorder()
	endpoints.AdminPatchChannelModel(rec, channelModelRequest(t, http.MethodPatch, "/api/admin/channels/lp-ch-a/models/"+createdImage.ID, secondImage), "lp-ch-a", createdImage.ID)
	updatedImage := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	if updatedImage.PriceVersion <= createdImage.PriceVersion || updatedImage.DisplayName != "契约图片二" || updatedImage.PriceCurrency != "USD" {
		t.Fatalf("updated image detail = %#v (before version=%d)", updatedImage, createdImage.PriceVersion)
	}
	formatMap, ok = updatedImage.CapabilityConfig["image"].(map[string]any)["responseFormat"].(map[string]any)
	if !ok || formatMap["supported"] != true || formatMap["default"] != "b64_json" {
		t.Fatalf("responseFormat lost after second save: %#v", updatedImage.CapabilityConfig["image"])
	}
	// HTTP GET 回读并核对数据库原始行。
	rec = httptest.NewRecorder()
	endpoints.AdminGetChannelModel(rec, httptest.NewRequest(http.MethodGet, "/api/admin/channels/models/"+createdImage.ID, nil), createdImage.ID)
	readbackImage := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	if readbackImage.PriceVersion != updatedImage.PriceVersion || readbackImage.PriceCurrency != "USD" {
		t.Fatalf("image readback = %#v", readbackImage)
	}
	var imageRow channelsmodel.ChannelModel
	if err := store.Where("id = ?", createdImage.ID).First(&imageRow).Error; err != nil {
		t.Fatalf("load image row: %v", err)
	}
	if imageRow.PriceCurrency != "USD" || !strings.Contains(imageRow.CapabilityConfigJSON, `"responseFormat":{"supported":true,"default":"b64_json"}`) {
		t.Fatalf("stored image row = currency %q config %s", imageRow.PriceCurrency, imageRow.CapabilityConfigJSON)
	}

	// 2. 文本模型：分时 Token 价档与 tokenPriceRules 二次保存不丢。
	textProfile := channelssvc.DefaultModelCapabilityConfigForProtocol("chat-completion", "text", "gpt-5")
	textRaw, err := json.Marshal(textProfile)
	if err != nil {
		t.Fatal(err)
	}
	textInput := channelssvc.AdminChannelModelSaveInput{
		ModelKey: "contract-text", ProviderModelKey: "gpt-5", DisplayName: "契约文本",
		Capability: "text", Protocol: "chat-completion", Enabled: true,
		PriceCurrency: "USD", BillingMode: "token", CapabilityConfig: textRaw,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			Name: "Token 档", BillingMode: "token", Enabled: true, PriceConfigured: true,
			InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 2_000_000,
			CachedTokenPriceMicrocredits: 500_000, CacheWriteTokenPriceMicrocredits: 750_000,
			TokenPriceRulesEnabled: true,
			TokenPriceRules: []pricevalue.TokenPriceRule{{
				Enabled: true, Weekdays: []int{1, 2, 3, 4, 5}, Start: "09:00", End: "18:00",
				InputTokenPriceMicrocredits: 800_000, OutputTokenPriceMicrocredits: 1_800_000,
				CachedTokenPriceMicrocredits: 400_000, CacheWriteTokenPriceMicrocredits: 600_000,
			}},
			CostPricing: &pricevalue.CreditCostPricing{
				Configured: true, InputTokenPriceMicrocredits: 400_000, OutputTokenPriceMicrocredits: 900_000,
			},
		}},
	}
	rec = httptest.NewRecorder()
	endpoints.AdminCreateChannelModel(rec, channelModelRequest(t, http.MethodPost, "/api/admin/channels/lp-ch-a/models", textInput), "lp-ch-a")
	createdText := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	if createdText.PriceCurrency != "USD" || len(createdText.PriceTiers) != 1 || !createdText.PriceTiers[0].TokenPriceRulesEnabled || len(createdText.PriceTiers[0].TokenPriceRules) != 1 {
		t.Fatalf("created text detail = %#v", createdText)
	}
	secondText := textInput
	secondText.DisplayName = "契约文本二"
	secondText.PriceTiers = append([]channelssvc.AdminChannelModelPriceTierInput(nil), textInput.PriceTiers...)
	secondText.PriceTiers[0].UnitPriceMicrocredits = 0
	rec = httptest.NewRecorder()
	endpoints.AdminPatchChannelModel(rec, channelModelRequest(t, http.MethodPatch, "/api/admin/channels/lp-ch-a/models/"+createdText.ID, secondText), "lp-ch-a", createdText.ID)
	updatedText := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	if updatedText.DisplayName != "契约文本二" || len(updatedText.PriceTiers) != 1 || len(updatedText.PriceTiers[0].TokenPriceRules) != 1 {
		t.Fatalf("updated text detail = %#v", updatedText)
	}
	rule := updatedText.PriceTiers[0].TokenPriceRules[0]
	if rule["start"] != "09:00" || rule["end"] != "18:00" || rule["outputTokenPriceMicrocredits"] != float64(1_800_000) {
		t.Fatalf("token price rule lost after second save: %#v", rule)
	}
	textModelRow, found, err := channelsrepository.NewStore(store).GetChannelModel("lp-ch-a", "contract-text")
	if err != nil || !found {
		t.Fatalf("load text model: found=%v err=%v", found, err)
	}
	if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&textModelRow); err != nil {
		t.Fatal(err)
	}
	if len(textModelRow.PriceTiers) != 1 || !textModelRow.PriceTiers[0].TokenPriceRulesEnabled || len(textModelRow.PriceTiers[0].TokenPriceRules) != 1 {
		t.Fatalf("stored text tiers = %#v", textModelRow.PriceTiers)
	}

	// 3. 视频模型：视频时长/帧率选择器与币种 CNY 二次保存不丢。
	videoProfile := channelssvc.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	videoRaw, err := json.Marshal(videoProfile)
	if err != nil {
		t.Fatal(err)
	}
	videoInput := channelssvc.AdminChannelModelSaveInput{
		ModelKey: "contract-video", ProviderModelKey: "veo-3", DisplayName: "契约视频",
		Capability: "video", Protocol: "gemini-veo", Enabled: true,
		PriceCurrency: "CNY", BillingMode: "per_second", CapabilityConfig: videoRaw,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{
			{Name: "5 秒 30fps", BillingMode: "per_second", Selector: map[string]string{"videoSeconds": "5", "fpsBand": "le30"}, UnitPriceMicrocredits: 2_000_000, Enabled: true, PriceConfigured: true},
			{Name: "10 秒 60fps", BillingMode: "per_second", Selector: map[string]string{"videoSeconds": "10", "fpsBand": "le60"}, UnitPriceMicrocredits: 3_000_000, Enabled: true, PriceConfigured: true},
		},
	}
	rec = httptest.NewRecorder()
	endpoints.AdminCreateChannelModel(rec, channelModelRequest(t, http.MethodPost, "/api/admin/channels/lp-ch-a/models", videoInput), "lp-ch-a")
	createdVideo := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	if createdVideo.PriceCurrency != "CNY" || len(createdVideo.PriceTiers) != 2 {
		t.Fatalf("created video detail = %#v", createdVideo)
	}
	if createdVideo.PriceTiers[0].Selector["videoSeconds"] != "5" || createdVideo.PriceTiers[0].Selector["fpsBand"] != "le30" ||
		createdVideo.PriceTiers[1].Selector["videoSeconds"] != "10" || createdVideo.PriceTiers[1].Selector["fpsBand"] != "le60" {
		t.Fatalf("video selector readback = %#v", createdVideo.PriceTiers)
	}
	secondVideo := videoInput
	secondVideo.DisplayName = "契约视频二"
	secondVideo.PriceTiers = append([]channelssvc.AdminChannelModelPriceTierInput(nil), videoInput.PriceTiers...)
	secondVideo.PriceTiers[0].ID = createdVideo.PriceTiers[0].ID
	secondVideo.PriceTiers[1].ID = createdVideo.PriceTiers[1].ID
	rec = httptest.NewRecorder()
	endpoints.AdminPatchChannelModel(rec, channelModelRequest(t, http.MethodPatch, "/api/admin/channels/lp-ch-a/models/"+createdVideo.ID, secondVideo), "lp-ch-a", createdVideo.ID)
	updatedVideo := decodeAdminModelDetail(t, decodeAdminEnvelope(t, rec, http.StatusOK))
	if updatedVideo.DisplayName != "契约视频二" || len(updatedVideo.PriceTiers) != 2 || updatedVideo.PriceTiers[0].Selector["videoSeconds"] != "5" ||
		updatedVideo.PriceTiers[1].Selector["fpsBand"] != "le60" {
		t.Fatalf("updated video detail = %#v", updatedVideo)
	}
	videoModelRow, found, err := channelsrepository.NewStore(store).GetChannelModel("lp-ch-a", "contract-video")
	if err != nil || !found {
		t.Fatalf("load video model: found=%v err=%v", found, err)
	}
	if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&videoModelRow); err != nil {
		t.Fatal(err)
	}
	if len(videoModelRow.PriceTiers) != 2 || videoModelRow.PriceTiers[0].Selector["videoSeconds"] != "5" || videoModelRow.PriceTiers[0].Selector["fpsBand"] != "le30" {
		t.Fatalf("stored video tiers = %#v", videoModelRow.PriceTiers)
	}

	// 4. 非法币种必须被 HTTP 400 拒绝，不落库。
	badCurrency := imageInput
	badCurrency.ModelKey = "contract-bad-currency"
	badCurrency.PriceCurrency = "BTC"
	rec = httptest.NewRecorder()
	endpoints.AdminCreateChannelModel(rec, channelModelRequest(t, http.MethodPost, "/api/admin/channels/lp-ch-a/models", badCurrency), "lp-ch-a")
	decodeAdminEnvelope(t, rec, http.StatusBadRequest)
	if _, found, err := channelsrepository.NewStore(store).GetChannelModel("lp-ch-a", "contract-bad-currency"); err != nil || found {
		t.Fatalf("invalid currency must not persist: found=%v err=%v", found, err)
	}
}

func TestAdminRuntimePolicyAndFeatureAvailabilityHTTPReadback(t *testing.T) {
	fixture := newLogicalPricingFixture(t)
	store := fixture.env.store
	configEndpoints := bindConfigurationHTTP(fixture.env.settings)
	featureEndpoints := bindSettingsHTTP(fixture.env.settings)
	adminAuth := usersdto.AuthUser{ID: "lp-admin", Username: "lp-admin", Role: "admin"}
	withAdmin := func(r *http.Request) *http.Request {
		return r.WithContext(userssvc.WithUser(r.Context(), adminAuth))
	}

	// 运行时策略越界值由服务端收敛保存；HTTP 回读与二次 GET 保持收敛结果，前端据此提示越界修正。
	policyBody := map[string]any{
		"resource": map[string]any{"resourceUploadMB": 5000, "recycleBinRetentionDays": 999, "agentStepTimeoutSeconds": 99999},
		"storage":  map[string]any{"transferTimeoutSeconds": 1, "errorBodyKB": 99999},
	}
	rec := httptest.NewRecorder()
	configEndpoints.AdminSaveRuntimePolicy(rec, withAdmin(channelModelRequest(t, http.MethodPut, "/api/admin/runtime-policy", policyBody)))
	savedEnvelope := decodeAdminEnvelope(t, rec, http.StatusOK)
	var savedPolicy struct {
		Resource struct {
			ResourceUploadMB        int64 `json:"resourceUploadMB"`
			RecycleBinRetentionDays int64 `json:"recycleBinRetentionDays"`
			AgentStepTimeoutSeconds int64 `json:"agentStepTimeoutSeconds"`
		} `json:"resource"`
		Storage struct {
			TransferTimeoutSeconds int   `json:"transferTimeoutSeconds"`
			ErrorBodyKB            int64 `json:"errorBodyKB"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(savedEnvelope.Data, &savedPolicy); err != nil {
		t.Fatal(err)
	}
	if savedPolicy.Resource.ResourceUploadMB != 999 || savedPolicy.Resource.RecycleBinRetentionDays != 30 ||
		savedPolicy.Resource.AgentStepTimeoutSeconds != 3600 || savedPolicy.Storage.TransferTimeoutSeconds != 10 || savedPolicy.Storage.ErrorBodyKB != 1024 {
		t.Fatalf("clamped runtime policy = %#v", savedPolicy)
	}
	rec = httptest.NewRecorder()
	configEndpoints.AdminRuntimePolicy(rec, withAdmin(httptest.NewRequest(http.MethodGet, "/api/admin/runtime-policy", nil)))
	readbackEnvelope := decodeAdminEnvelope(t, rec, http.StatusOK)
	var readbackPolicy struct {
		Resource struct {
			ResourceUploadMB int64 `json:"resourceUploadMB"`
		} `json:"resource"`
	}
	if err := json.Unmarshal(readbackEnvelope.Data, &readbackPolicy); err != nil || readbackPolicy.Resource.ResourceUploadMB != 999 {
		t.Fatalf("runtime policy HTTP readback = %+v err=%v", readbackPolicy, err)
	}
	dbPolicy, err := fixture.env.settings.RuntimePolicy()
	if err != nil || dbPolicy.Resource.ResourceUploadMB != 999 || dbPolicy.Storage.TransferTimeoutSeconds != 10 {
		t.Fatalf("runtime policy DB readback = %#v err=%v", dbPolicy, err)
	}

	// 功能开关关闭保存后 HTTP GET 与数据库投影一致生效。
	featureBody := map[string]any{"features": map[string]any{
		"creditsEnabled": false, "frontendModelsEnabled": false, "pluginCenterEnabled": false, "systemPluginsVisibleToUsers": true,
	}}
	rec = httptest.NewRecorder()
	featureEndpoints.AdminSaveFeatureAvailability(rec, withAdmin(channelModelRequest(t, http.MethodPut, "/api/admin/settings/features", featureBody)))
	featureEnvelope := decodeAdminEnvelope(t, rec, http.StatusOK)
	var featureResponse struct {
		Features struct {
			CreditsEnabled        bool `json:"creditsEnabled"`
			FrontendModelsEnabled bool `json:"frontendModelsEnabled"`
			PluginCenterEnabled   bool `json:"pluginCenterEnabled"`
			SystemPluginsVisible  bool `json:"systemPluginsVisibleToUsers"`
		} `json:"features"`
	}
	if err := json.Unmarshal(featureEnvelope.Data, &featureResponse); err != nil {
		t.Fatal(err)
	}
	if featureResponse.Features.CreditsEnabled || featureResponse.Features.FrontendModelsEnabled ||
		featureResponse.Features.PluginCenterEnabled || !featureResponse.Features.SystemPluginsVisible {
		t.Fatalf("feature save response = %#v", featureResponse.Features)
	}
	rec = httptest.NewRecorder()
	featureEndpoints.AdminFeatureAvailability(rec, withAdmin(httptest.NewRequest(http.MethodGet, "/api/admin/settings/features", nil)))
	readFeature := decodeAdminEnvelope(t, rec, http.StatusOK)
	if err := json.Unmarshal(readFeature.Data, &featureResponse); err != nil || featureResponse.Features.CreditsEnabled {
		t.Fatalf("feature HTTP readback = %#v err=%v", featureResponse.Features, err)
	}
	storedFeatures, err := settingssvc.GetFeatureAvailability(store)
	if err != nil || storedFeatures.CreditsEnabled || storedFeatures.FrontendModelsEnabled {
		t.Fatalf("stored feature availability = %#v err=%v", storedFeatures, err)
	}
	enabled, err := fixture.env.settings.FeatureEnabled("credits")
	if err != nil || enabled {
		t.Fatalf("feature credits enabled = %v err=%v, want false", enabled, err)
	}
}
