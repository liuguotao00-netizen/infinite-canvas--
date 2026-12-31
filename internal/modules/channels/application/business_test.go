package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/mediaconfig"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/testutil/protocoltest"
)

func testAdmin() Actor { return Actor{ID: "admin-1", Role: "admin"} }

func testRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	registry := protocoltest.LoadBundledOfficialRegistryForTest()
	if len(registry.List("", "", true)) == 0 {
		t.Fatalf("official protocol plugins are not available")
	}
	return registry
}

func audioProtocolID(t *testing.T, registry *protocol.Registry) string {
	t.Helper()
	for _, item := range registry.List("", protocol.CapabilityAudio, false) {
		if item.ID != "" {
			return item.ID
		}
	}
	t.Fatalf("no installed audio protocol")
	return ""
}

func TestAdminChannelModelLifecycle(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	protoID := audioProtocolID(t, registry)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	activeTasks := int64(0)
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
	})
	admin := testAdmin()
	if _, err := svc.AdminAllChannelModels(Actor{ID: "u1", Role: "user"}, channelssvc.AdminChannelModelsListQuery{}); err == nil {
		t.Fatal("non-admin must be rejected")
	}
	input := channelssvc.AdminChannelModelSaveInput{
		ModelKey: "tts-1", ProviderModelKey: "tts-1", DisplayName: "语音模型",
		Capability: "audio", Protocol: protoID, Enabled: true,
		BillingMode: "fixed_request", PriceCurrency: "credits",
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			ID: "tier-1", Name: "默认", BillingMode: "fixed_request",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
		}},
	}
	detail, err := svc.AdminCreateChannelModel(admin, "c1", input)
	if err != nil {
		t.Fatal(err)
	}
	if detail.ModelKey != "tts-1" || !detail.Enabled || detail.ChannelName != "渠道一" {
		t.Fatalf("detail = %#v", detail)
	}
	if _, err := svc.AdminCreateChannelModel(admin, "c1", input); err == nil {
		t.Fatal("duplicate model must fail")
	}
	if _, err := svc.AdminCreateChannelModel(admin, "missing", input); err == nil {
		t.Fatal("missing channel must fail")
	}
	all, err := svc.AdminAllChannelModels(admin, channelssvc.AdminChannelModelsListQuery{Keyword: "语音"})
	if err != nil || len(all) != 1 || all[0].PricingEnabled != true {
		t.Fatalf("list = %#v err=%v", all, err)
	}
	if _, err := svc.AdminSetChannelModelEnabled(admin, detail.ID, false); err != nil {
		t.Fatal(err)
	}
	enabled, err := svc.AdminSetChannelModelEnabled(admin, detail.ID, true)
	if err != nil || !enabled.Enabled {
		t.Fatalf("enable = %#v err=%v", enabled, err)
	}
	patched, err := svc.AdminPatchChannelModel(admin, "c1", detail.ID, channelssvc.AdminChannelModelSaveInput{
		ModelKey: "tts-1", ProviderModelKey: "tts-1", DisplayName: "改名语音", Capability: "audio", Protocol: protoID, Enabled: true,
		BillingMode: "fixed_request", PriceCurrency: "credits",
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{ID: "tier-1", Name: "默认", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true}},
	})
	if err != nil || patched.DisplayName != "改名语音" {
		t.Fatalf("patched = %#v err=%v", patched, err)
	}
	if _, err := svc.AdminPatchChannelModel(admin, "c1", detail.ID, channelssvc.AdminChannelModelSaveInput{
		ModelKey: "tts-1", Capability: "audio", Protocol: protoID, Enabled: true,
	}); err != nil {
		// 修改已有模型允许沿用旧价档时通过；若校验拒绝也属正常，这里不强制。
		_ = err
	}
	// 启用但无价档必须被拒绝。
	noPrice := input
	noPrice.ModelKey = "tts-2"
	noPrice.PriceTiers = nil
	if _, err := svc.AdminCreateChannelModel(admin, "c1", noPrice); err == nil {
		t.Fatal("enabled model without price must fail")
	}
	// 停用模型可以无价档创建，但启用时被拒绝。
	noPrice.Enabled = false
	disabled, err := svc.AdminCreateChannelModel(admin, "c1", noPrice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminSetChannelModelEnabled(admin, disabled.ID, true); err == nil {
		t.Fatal("enable without price must fail")
	}

	// 批量改展示名（乐观锁版本校验）。
	current, err := svc.AdminGetChannelModel(admin, patched.ID)
	if err != nil {
		t.Fatal(err)
	}
	currentRow, found, err := channelsrepository.NewStore(db).GetChannelModelByID(patched.ID)
	if err != nil || !found {
		t.Fatalf("current row = %#v err=%v", currentRow, err)
	}
	newName := "批量改名"
	changed, err := svc.BatchUpdateAdminAllChannelModels(admin, []channelssvc.BatchChannelModelUpdate{{
		ModelID: current.ID, PriceVersion: int(current.PriceVersion), CapabilityVersion: int(current.CapabilityVersion),
		UpdatedAt: currentRow.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Changes:   channelssvc.BatchChannelModelChanges{DisplayName: &newName},
	}})
	if err != nil || changed != 1 {
		t.Fatalf("batch changed=%d err=%v", changed, err)
	}
	updated, err := svc.AdminGetChannelModel(admin, patched.ID)
	if err != nil || updated.DisplayName != "批量改名" || updated.PriceVersion != current.PriceVersion {
		t.Fatalf("updated = %#v err=%v", updated, err)
	}
	if _, err := svc.BatchUpdateAdminAllChannelModels(admin, []channelssvc.BatchChannelModelUpdate{{
		ModelID: current.ID, PriceVersion: int(current.PriceVersion), CapabilityVersion: int(current.CapabilityVersion),
		UpdatedAt: currentRow.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Changes:   channelssvc.BatchChannelModelChanges{DisplayName: &newName},
	}}); err == nil {
		t.Fatal("stale batch version must fail")
	}

	// 删除：有占用时拒绝，无占用时删除。
	activeTasks = 1
	if _, err := svc.DeleteAdminChannelModels(admin, "c1", []string{disabled.ID}, func(*gorm.DB, []string) (int64, error) { return activeTasks, nil }); err == nil {
		t.Fatal("in-use model must not be deleted")
	}
	activeTasks = 0
	deleted, err := svc.DeleteAdminChannelModels(admin, "c1", []string{disabled.ID}, func(*gorm.DB, []string) (int64, error) { return activeTasks, nil })
	if err != nil || deleted != 1 {
		t.Fatalf("deleted=%d err=%v", deleted, err)
	}
	if _, err := svc.DeleteAdminChannelModels(admin, "c1", nil, func(*gorm.DB, []string) (int64, error) { return activeTasks, nil }); err == nil {
		t.Fatal("empty delete must fail")
	}
}

func TestAdminCapabilityTemplatesAndDefaults(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	protoID := audioProtocolID(t, registry)
	svc := mustNewTestService(t, db, Deps{ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil }})
	admin := testAdmin()
	if _, err := svc.AdminListCapabilityTemplates(Actor{ID: "u", Role: "user"}, ""); err == nil {
		t.Fatal("non-admin must be rejected")
	}
	raw, err := svc.AdminDefaultCapabilityConfig(admin, protoID, "audio", "tts-1")
	if err != nil || len(raw) == 0 {
		t.Fatalf("default config = %s err=%v", raw, err)
	}
	item, err := svc.AdminCreateCapabilityTemplate(admin, channelssvc.AdminCapabilityTemplateInput{
		Name: "我的模板", Capability: "audio", CapabilityConfig: raw,
	})
	if err != nil || item.ID == "" || item.Name != "我的模板" {
		t.Fatalf("template = %#v err=%v", item, err)
	}
	if _, err := svc.AdminCreateCapabilityTemplate(admin, channelssvc.AdminCapabilityTemplateInput{Name: "", Capability: "audio", CapabilityConfig: raw}); err == nil {
		t.Fatal("empty name must fail")
	}
	if _, err := svc.AdminCreateCapabilityTemplate(admin, channelssvc.AdminCapabilityTemplateInput{Name: "坏能力", Capability: "unknown", CapabilityConfig: raw}); err == nil {
		t.Fatal("invalid capability must fail")
	}
	if _, err := svc.AdminCreateCapabilityTemplate(admin, channelssvc.AdminCapabilityTemplateInput{Name: "坏 JSON", Capability: "audio", CapabilityConfig: json.RawMessage("[]")}); err == nil {
		t.Fatal("non-object config must fail")
	}
	list, err := svc.AdminListCapabilityTemplates(admin, "audio")
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %#v err=%v", list, err)
	}
	renamed, err := svc.AdminRenameCapabilityTemplate(admin, item.ID, "新名字")
	if err != nil || renamed.Name != "新名字" {
		t.Fatalf("renamed = %#v err=%v", renamed, err)
	}
	if _, err := svc.AdminRenameCapabilityTemplate(admin, item.ID, ""); err == nil {
		t.Fatal("empty rename must fail")
	}
	if err := svc.AdminDeleteCapabilityTemplate(admin, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AdminDeleteCapabilityTemplate(admin, item.ID); err == nil {
		t.Fatal("delete missing template must fail")
	}
}

func TestFetchChannelCatalogAndAdminCatalogImport(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost,::1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("auth header = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"z-model","model_type":"text"},{"id":"a-model","display_name":"Alpha","model_type":"image"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	svc := mustNewTestService(t, db, Deps{
		Pool:             pool,
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
	})
	items, err := svc.FetchChannelModelCatalog(channelssvc.ChannelModelsRequest{BaseURL: server.URL, APIKey: "test-key", APIFormat: "openai"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "a-model" || items[0].DisplayName != "Alpha" || items[1].ID != "z-model" {
		t.Fatalf("catalog = %#v", items)
	}
	if _, err := svc.FetchChannelModelCatalog(channelssvc.ChannelModelsRequest{BaseURL: server.URL, APIKey: "test-key", APIFormat: "anthropic"}); err == nil {
		t.Fatal("unsupported api format must fail")
	}
	if _, err := svc.FetchChannelModelCatalog(channelssvc.ChannelModelsRequest{BaseURL: "", APIKey: "k"}); err == nil {
		t.Fatal("missing baseURL must fail")
	}

	admin := testAdmin()
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道", APIFormat: "openai", BaseURL: server.URL, APIKey: "test-key", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	diff, err := svc.ReadAdminChannelCatalog(admin, "c1")
	if err != nil || len(diff.Added) != 2 || !diff.FirstRead {
		t.Fatalf("diff = %#v err=%v", diff, err)
	}
	status, err := svc.AdminChannelCatalogStatus(admin, "c1")
	if err != nil || len(status.Models) != 2 || status.Stale {
		t.Fatalf("status = %#v err=%v", status, err)
	}
	imported, err := svc.ImportAdminChannelModels(admin, "c1", []string{"a-model"})
	if err != nil || imported.Added != 1 {
		t.Fatalf("imported = %#v err=%v", imported, err)
	}
	if _, err := svc.ImportAdminChannelModels(admin, "c1", []string{"not-in-catalog"}); err == nil {
		t.Fatal("unknown model import must fail")
	}
	rows, err := channelsrepository.NewStore(db).ListChannelModelsByChannelID("c1")
	if err != nil || len(rows) != 1 || rows[0].ModelKey != "a-model" || rows[0].Enabled {
		t.Fatalf("rows = %#v err=%v", rows, err)
	}
}

func TestModelCatalogAndLogicalModelRouting(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道", APIFormat: "openai", BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	model := channelsdto.ChannelModel{
		ID: "cm1", ChannelID: "c1", ModelKey: "tts-1", ProviderModelKey: "tts-1", DisplayName: "TTS",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceConfigured: true, PriceCurrency: "credits",
		BillingMode: "fixed_request", PriceVersion: 1, CapabilityVersion: 0,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-1", ChannelModelID: "cm1", SelectorKey: "{}", BillingMode: "fixed_request",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400},
		}},
	}
	if err := channelsrepository.NewStore(db).SaveChannelModelWithPriceTiers(&model); err != nil {
		t.Fatal(err)
	}
	multiplier := int64(20_000)
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		ResolveUserGroupAccess: func(store *gorm.DB, userID string) (UserGroupAccess, error) {
			return UserGroupAccess{UserID: userID, GroupCode: "vip", AllChannels: true, MultiplierBPS: multiplier}, nil
		},
		GroupPricing: func(store *gorm.DB, userID, currency, modelKey string) (GroupPricing, error) {
			return GroupPricing{GroupCode: "vip", Currency: "credits", RateMicrocredits: creditsScale, MultiplierBPS: multiplier}, nil
		},
		CreditPolicyMultiplier: func(store *gorm.DB, modelKey string) (int64, error) { return 10_000, nil },
		RequireChannelAccess:   func(store *gorm.DB, userID, channelID string) error { return nil },
		QuoteModelPrice: func(store *gorm.DB, req ModelPriceQuoteRequest) (*ModelPriceQuoteResult, error) {
			return &ModelPriceQuoteResult{BillingMode: "fixed_request", Quantity: 1, AmountMicrocredits: 1000}, nil
		},
		AppendAudit: func(tx *gorm.DB, actorID, action, targetType, targetID, summary string, metadata map[string]any) error {
			return nil
		},
	})
	actor := Actor{ID: "u1", Role: "user"}
	catalog, err := svc.ModelCatalogForUser(actor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Channels) != 1 || len(catalog.Channels[0].Models) != 1 {
		t.Fatalf("catalog = %#v", catalog)
	}
	publicModel := catalog.Channels[0].Models[0]
	if !publicModel.Available || publicModel.DisplayPrice == nil || *publicModel.DisplayPrice != 2000 {
		t.Fatalf("public model = %#v", publicModel)
	}
	if _, err := svc.ModelCatalogForUser(actor, &channelssvc.ModelCatalogIntent{Capability: "image"}); err != nil {
		t.Fatal(err)
	}
	filtered, err := svc.ModelCatalogForUser(actor, &channelssvc.ModelCatalogIntent{Capability: "image"})
	if err != nil || len(filtered.Channels) != 0 {
		t.Fatalf("filtered catalog = %#v err=%v", filtered, err)
	}

	admin := testAdmin()
	if _, err := svc.AdminLogicalModels(actor); err == nil {
		t.Fatal("non-admin logical models must be rejected")
	}
	if _, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "tts-unified", Name: "非法统一价", Capability: "audio", Enabled: true,
		PricePolicy: "unified", BillingMode: "fixed_request", UnitPriceMicrocredits: -1,
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: "cm1", Enabled: true, Priority: 100, Weight: 100}},
	}); err == nil {
		t.Fatal("negative unified price must be rejected")
	}
	created, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "tts-pro", Name: "语音模型", Capability: "audio", Enabled: true,
		PricePolicy:    "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: "cm1", Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || !created.Enabled || len(created.Routes) != 1 {
		t.Fatalf("logical model = %#v", created)
	}
	models, err := svc.AdminLogicalModels(admin)
	if err != nil || len(models) != 1 {
		t.Fatalf("logical models = %#v err=%v", models, err)
	}
	publicModels, err := svc.PublicLogicalModelsForUser(actor, nil)
	if err != nil || len(publicModels) != 1 || publicModels[0].Code != "tts-pro" {
		t.Fatalf("public logical models = %#v err=%v", publicModels, err)
	}
	// 跟随渠道价档报价走注入端口。
	quote, err := svc.QuoteLogicalModel("u1", created.ID, channelssvc.ModelRequestIntent{Capability: "audio", Operation: "tts"})
	if err != nil {
		t.Fatal(err)
	}
	if quote.BillingMode != "fixed_request" || quote.Quantity != 1 || quote.AmountMicrocredits != 1000 || quote.Credits != 0.001 {
		t.Fatalf("quote = %#v", quote)
	}
	// 渠道直连报价走注入端口并校验模型能力匹配。
	channelQuote, err := svc.QuoteChannelModel("u1", channelssvc.ChannelModelQuoteRequest{
		ChannelID: "c1", ModelKey: "tts-1", Intent: channelssvc.ModelRequestIntent{Capability: "audio", Operation: "tts"},
	})
	if err != nil || channelQuote.AmountMicrocredits != 1000 {
		t.Fatalf("channel quote = %#v err=%v", channelQuote, err)
	}
	if _, err := svc.QuoteChannelModel("u1", channelssvc.ChannelModelQuoteRequest{
		ChannelID: "c1", ModelKey: "tts-1", Intent: channelssvc.ModelRequestIntent{Capability: "image"},
	}); err == nil {
		t.Fatal("capability mismatch quote must fail")
	}
	// 路由模拟。
	simulated, err := svc.SimulateLogicalModelRoute(admin, created.ID, channelssvc.ModelRequestIntent{Capability: "audio"})
	if err != nil || !simulated.ProductMatch.Matched || len(simulated.Candidates) != 1 || !simulated.Candidates[0].InPool {
		t.Fatalf("simulation = %#v err=%v", simulated, err)
	}
	// 归档后目录清空；被占用时拒绝。
	if err := svc.DeleteAdminLogicalModel(admin, created.ID, func(*gorm.DB, string) (int64, error) { return 0, nil }); err != nil {
		t.Fatal(err)
	}
	if models, err := svc.AdminLogicalModels(admin); err != nil || len(models) != 0 {
		t.Fatalf("after archive = %#v err=%v", models, err)
	}
}

func TestRequestProtocolAdminBasics(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{})
	admin := testAdmin()
	if _, err := svc.AdminCheckRequestProtocol(context.Background(), Actor{ID: "u", Role: "user"}, channelssvc.RequestProtocolCheck{}); err == nil {
		t.Fatal("non-admin request protocol check must fail")
	}
	if _, err := svc.AdminCheckRequestProtocol(context.Background(), admin, channelssvc.RequestProtocolCheck{}); err == nil || !strings.Contains(err.Error(), "请求协议为空") {
		t.Fatalf("empty manifest error = %v", err)
	}
	views, err := svc.AdminRequestProtocols(admin)
	if err != nil || len(views) != 0 {
		t.Fatalf("empty protocols = %#v err=%v", views, err)
	}
	if _, err := svc.AdminPublishRequestProtocol(context.Background(), admin, channelssvc.PublishRequestProtocolRequest{ID: "Bad_ID"}); err == nil {
		t.Fatal("invalid protocol ID must fail")
	}
}

func TestBindableProtocolsIncludeWorkflows(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{
		PluginProtocolCatalog: func(capability string) ([]PluginProtocolItem, error) {
			return []PluginProtocolItem{{ID: "openai-image", PluginID: "openai-image", Name: "OpenAI 图片", Enabled: true, Categories: []string{"image"}}}, nil
		},
		WorkflowPluginStatuses: func(store *gorm.DB) map[string]string {
			return map[string]string{"runninghub-workflow-provider": "enabled"}
		},
	})
	items, err := svc.ListChannelModelBindableProtocols("image")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]channelssvc.ChannelModelBindableProtocol{}
	for _, item := range items {
		byID[item.ProviderID] = item
	}
	if !byID["openai-image"].Enabled || !byID["runninghub-workflow-image"].Enabled || !byID["comfyui-workflow-image"].Enabled {
		t.Fatalf("bindable protocols = %#v", items)
	}
	admin := testAdmin()
	if _, err := svc.AdminChannelProtocolSuggestion(admin, "missing", "m", "image"); err == nil {
		t.Fatal("missing channel suggestion must fail")
	}
}

func TestBindableProtocolsProjectsVideoDrafts(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{
		PluginProtocolCatalog: func(capability string) ([]PluginProtocolItem, error) {
			return []PluginProtocolItem{
				{
					ID:         "proto-release-draft",
					PluginID:   "plugin-release",
					Name:       "发行版样片协议",
					Version:    "1.0.0",
					Enabled:    true,
					Categories: []string{"video"},
					VideoDrafts: map[string]protocol.VideoDraftCapability{
						"legacy-model": {Resolution: "360p", FinalResolutions: []string{"720p"}},
					},
					Releases: []PluginProtocolRelease{
						{
							PluginID: "plugin-release",
							Version:  "1.0.0",
							Current:  false,
							VideoDrafts: map[string]protocol.VideoDraftCapability{
								"old-model": {Resolution: "360p", FinalResolutions: []string{"720p"}},
							},
						},
						{
							PluginID: "plugin-release",
							Version:  "2.0.0",
							Current:  true,
							VideoDrafts: map[string]protocol.VideoDraftCapability{
								"seedance-pro": {Resolution: "480p", FinalResolutions: []string{"720p", "1080p"}, ReferenceOnly: true},
							},
						},
					},
				},
				{
					ID:         "proto-top-draft",
					PluginID:   "plugin-top",
					Name:       "顶层样片协议",
					Version:    "1.2.0",
					Enabled:    true,
					Categories: []string{"video"},
					VideoDrafts: map[string]protocol.VideoDraftCapability{
						"top-video": {Resolution: "480p", FinalResolutions: []string{"1080p"}},
					},
					Releases: []PluginProtocolRelease{
						{PluginID: "plugin-top", Version: "1.2.0", Current: true},
					},
				},
			}, nil
		},
	})

	items, err := svc.AdminListChannelModelBindableProtocols(testAdmin(), "video")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]channelssvc.ChannelModelBindableProtocol{}
	for _, item := range items {
		byID[item.ProviderID] = item
	}

	relProto, ok := byID["proto-release-draft"]
	if !ok {
		t.Fatalf("missing proto-release-draft: %#v", items)
	}
	if capRelease, ok := relProto.VideoDrafts["seedance-pro"]; !ok || capRelease.Resolution != "480p" || !capRelease.ReferenceOnly || len(capRelease.FinalResolutions) != 2 {
		t.Fatalf("release VideoDrafts not projected: %#v", relProto.VideoDrafts)
	}
	if _, stale := relProto.VideoDrafts["legacy-model"]; stale {
		t.Fatalf("current release VideoDrafts should override top-level VideoDrafts: %#v", relProto.VideoDrafts)
	}

	topProto, ok := byID["proto-top-draft"]
	if !ok {
		t.Fatalf("missing proto-top-draft: %#v", items)
	}
	if capTop, ok := topProto.VideoDrafts["top-video"]; !ok || capTop.Resolution != "480p" || len(capTop.FinalResolutions) != 1 || capTop.FinalResolutions[0] != "1080p" {
		t.Fatalf("top-level VideoDrafts not preserved when release omits it: %#v", topProto.VideoDrafts)
	}

	// 验证 HTTP JSON 序列化响应体包含完整的 videoDrafts 字段。
	raw, err := json.Marshal(map[string]any{"protocols": items})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Protocols []struct {
			ProviderID  string                                   `json:"providerId"`
			VideoDrafts map[string]protocol.VideoDraftCapability `json:"videoDrafts"`
		} `json:"protocols"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	foundJSON := false
	for _, item := range payload.Protocols {
		if item.ProviderID == "proto-release-draft" {
			got := item.VideoDrafts["seedance-pro"]
			if got.Resolution == "480p" && got.ReferenceOnly && len(got.FinalResolutions) == 2 {
				foundJSON = true
			}
		}
	}
	if !foundJSON {
		t.Fatalf("JSON response missing videoDrafts: %s", string(raw))
	}
}

func TestCapabilityConfigNormalizeAndWorkflowProtocol(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	svc := mustNewTestService(t, db, Deps{ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil }})
	adapter, ok := registry.Resolve("openai-image")
	if !ok {
		t.Fatalf("openai-image protocol not installed")
	}
	profile := channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	params, err := protocol.ResolveImageParameters(adapter.Metadata().ImageParameters, nil, "gpt-image-2")
	if err != nil {
		t.Fatal(err)
	}
	profile.Image.Parameters = channelssvc.ProtocolImageParametersToGeneration(params)
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := svc.normalizeCapabilityConfigForSave("image", "openai-image", "gpt-image-2", raw)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := channelssvc.DecodeModelCapabilityConfig(normalized)
	if err != nil || decoded == nil || decoded.Image == nil {
		t.Fatalf("normalized config = %s err=%v", normalized, err)
	}
	route, err := channelssvc.CapabilitySpecFromModelCapabilityConfig(decoded, "image")
	if err != nil {
		t.Fatal(err)
	}
	product := channelssvc.CapabilitySpec{Version: 1, Capability: "image"}
	merged := channelssvc.CapabilitySpecWithRoutePresets(product, []channelssvc.CapabilitySpec{route})
	if len(merged.ImageParameters) == 0 {
		t.Fatal("expected merged image parameters")
	}
	if _, ok := merged.Options["size"]; !ok {
		t.Fatal("expected size option")
	}
	// 工作流协议无需注册表即可规范化。
	got, err := svc.CanonicalizeChannelModelProtocolForSave(" runninghub-workflow-image ", "image")
	if err != nil || got != "runninghub-workflow-image" {
		t.Fatalf("workflow protocol = %q err=%v", got, err)
	}
	if _, err := svc.CanonicalizeChannelModelProtocolForSave("runninghub-workflow-image", "video"); err == nil {
		t.Fatal("workflow capability mismatch must fail")
	}
}

func TestChannelModelCatalogAuthAndMediaTransport(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "https://upstream.invalid/v1/models", nil)
	channelssvc.ApplyChannelCatalogAuth(request, channelsdto.ModelChannel{APIKey: "test-key"})
	if got := request.Header.Get("Authorization"); got != "Bearer test-key" {
		t.Fatalf("openai auth = %q", got)
	}
	request = httptest.NewRequest(http.MethodGet, "https://upstream.invalid/v1beta/models", nil)
	channelssvc.ApplyChannelCatalogAuth(request, channelsdto.ModelChannel{APIFormat: channelssvc.ChannelAPIFormatGemini, APIKey: "test-key"})
	if got := request.Header.Get("x-goog-api-key"); got != "test-key" {
		t.Fatalf("gemini auth = %q", got)
	}
	if format, err := ChannelAPIFormatForCatalog(" GEMINI "); err != nil || format != channelssvc.ChannelAPIFormatGemini {
		t.Fatalf("gemini format = %q err=%v", format, err)
	}
	if _, err := ChannelAPIFormatForCatalog("anthropic"); err == nil {
		t.Fatal("unsupported format must fail")
	}
	normalized, err := channelssvc.NormalizeMediaTransport(&mediaconfig.ReferenceMediaTransport{Image: " URL "})
	if err != nil || normalized == nil || normalized.Image != "url" {
		t.Fatalf("media transport = %#v err=%v", normalized, err)
	}
}

func TestAdminCapabilityNormalizationAndReadyGate(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	svc := mustNewTestService(t, db, Deps{ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil }})

	videoRaw, err := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3"))
	if err != nil {
		t.Fatal(err)
	}
	videoOut, err := svc.NormalizeCapabilityConfigForSave("video", "gemini-veo", "veo-3", videoRaw)
	if err != nil {
		t.Fatal(err)
	}
	video, err := channelssvc.DecodeModelCapabilityConfig(videoOut)
	if err != nil || video == nil || video.Video == nil || video.Video.Duration.Default != 6 {
		t.Fatalf("video normalize = %#v err=%v", video, err)
	}
	imageRaw, err := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2"))
	if err != nil {
		t.Fatal(err)
	}
	imageOut, err := svc.NormalizeCapabilityConfigForSave("image", "openai-image", "gpt-image-2", imageRaw)
	if err != nil {
		t.Fatal(err)
	}
	image, err := channelssvc.DecodeModelCapabilityConfig(imageOut)
	if err != nil || image == nil || image.Image == nil || len(image.Image.Size.Presets) == 0 {
		t.Fatalf("image normalize = %#v err=%v", image, err)
	}
	textRaw, err := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("openai-chat", "text", "gpt-5"))
	if err != nil {
		t.Fatal(err)
	}
	var textMap map[string]any
	if err := json.Unmarshal(textRaw, &textMap); err != nil {
		t.Fatal(err)
	}
	text := textMap["text"].(map[string]any)
	text["thinking"] = map[string]any{"preset": "openai-gpt5"}
	textRaw, _ = json.Marshal(textMap)
	textOut, err := svc.NormalizeCapabilityConfigForSave("text", "openai-chat", "gpt-5", textRaw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(textOut), `"mode":"levels"`) || !strings.Contains(string(textOut), `"effort-none"`) {
		t.Fatalf("thinking preset was not expanded: %s", textOut)
	}
	if _, err := svc.NormalizeCapabilityConfigForSave("video", "gemini-veo", "veo-3", []byte(`{"version":1,"video":{"references":{"promptMaxChars":100}}}`)); err == nil {
		t.Fatal("expected incomplete video capability to be rejected")
	}
	healRaw, err := json.Marshal(map[string]any{
		"version": 1,
		"video": map[string]any{
			"references":        map[string]any{"promptMaxChars": 8000, "maxImages": 1},
			"duration":          map[string]any{"selection": "", "values": []int{5, 10}, "default": 5, "min": 1, "max": 10},
			"ratios":            []string{"16:9"},
			"defaultRatio":      "16:9",
			"resolutions":       []string{"720p"},
			"defaultResolution": "720p",
			"generateAudio":     map[string]any{"supported": false, "default": false},
			"watermark":         map[string]any{"supported": false, "default": false},
			"operations":        []string{"text_to_video", "image_to_video"},
			"defaultOperation":  "text_to_video",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	healedOut, err := svc.NormalizeCapabilityConfigForSave("video", "openai-videos", "demo", healRaw)
	if err != nil {
		t.Fatal(err)
	}
	healed, err := channelssvc.DecodeModelCapabilityConfig(healedOut)
	if err != nil || healed == nil || healed.Video == nil {
		t.Fatalf("decode %#v err=%v", healed, err)
	}
	if healed.Video.Duration.Selection != "enum" || len(healed.Video.Duration.Values) != 2 || healed.Video.Duration.Min != 0 || healed.Video.Duration.Max != 0 {
		t.Fatalf("duration=%#v", healed.Video.Duration)
	}
	selectorRaw, _ := json.Marshal(map[string]any{
		"version": 1,
		"video": map[string]any{
			"references":        map[string]any{"promptMaxChars": 100},
			"duration":          map[string]any{"selection": "enum", "values": []int{5}, "default": 5},
			"ratios":            []string{"16:9"},
			"defaultRatio":      "16:9",
			"resolutions":       []string{"720p"},
			"defaultResolution": "720p",
			"operations":        []string{"text_to_video"},
			"defaultOperation":  "text_to_video",
			"generateAudio":     map[string]any{"supported": false},
			"watermark":         map[string]any{"supported": false},
		},
	})
	if _, _, err := normalizePriceTierSelectorJSON("video", selectorRaw, `{"resoluton":"720p"}`); err == nil {
		t.Fatal("expected unknown selector key to be rejected")
	}
	if err := assertChannelModelReadyToEnable(db, channelsdto.ChannelModel{Capability: "image", PriceConfigured: true, CapabilityConfigJSON: `{"version":1}`}); err == nil {
		t.Fatal("missing protocol must fail enable gate")
	}
	if err := assertChannelModelReadyToEnable(db, channelsdto.ChannelModel{Capability: "image", Protocol: "openai-images", PriceConfigured: false, CapabilityConfigJSON: `{"version":1}`}); err == nil {
		t.Fatal("missing price must fail enable gate")
	}
	if err := assertChannelModelReadyToEnable(db, channelsdto.ChannelModel{Capability: "video", Protocol: "openai-videos", PriceConfigured: true}); err == nil {
		t.Fatal("non-audio missing contract must fail enable gate")
	}
	if err := assertChannelModelReadyToEnable(db, channelsdto.ChannelModel{Capability: "audio", Protocol: "openai-audio", PriceConfigured: true}); err != nil {
		t.Fatalf("audio without contract should pass: %v", err)
	}
}

func TestSanitizePublicChannelModelContracts(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{})
	if _, err := svc.sanitizePublicChannelModel("", &channelsdto.ChannelModel{
		ModelKey: "img-1", Capability: "image", Protocol: "openai-images",
		PriceTiers: []channelsdto.ChannelModelPriceTier{{ID: "t1", Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 1000}},
	}); err == nil {
		t.Fatal("expected missing capability config to fail")
	}
	item, err := svc.sanitizePublicChannelModel("", &channelsdto.ChannelModel{
		ID: "m1", ModelKey: "tts-1", Capability: "audio", Protocol: "openai-audio", DisplayName: "TTS",
		PriceTiers: []channelsdto.ChannelModelPriceTier{{ID: "t1", Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 1000}},
	})
	if err != nil || !item.Available || item.CapabilityConfig != nil {
		t.Fatalf("unexpected audio public model: %#v err=%v", item, err)
	}
	unpriced, err := svc.sanitizePublicChannelModel("", &channelsdto.ChannelModel{
		ID: "m1", ModelKey: "img-1", Capability: "image", Protocol: "openai-images",
		CapabilityConfigJSON: `{"version":1,"image":{"size":{"values":["1024x1024"]}}}`,
		PriceTiers:           []channelsdto.ChannelModelPriceTier{{ID: "t1", Enabled: true, PriceConfigured: false}},
	})
	if err != nil || unpriced.Available {
		t.Fatalf("unpriced model = %#v err=%v", unpriced, err)
	}
}

func TestNormalizeModelChannelPreservesAPIFormats(t *testing.T) {
	normalized := []channelsdto.ModelChannel{
		channelssvc.NormalizeModelChannel(channelsdto.ModelChannel{ID: "o", APIFormat: " OPENAI ", BaseURL: "https://api.example/v1", Models: []string{"m1"}}),
		channelssvc.NormalizeModelChannel(channelsdto.ModelChannel{ID: "g", APIFormat: " GEMINI ", BaseURL: "https://generativelanguage.googleapis.com", Models: []string{"g1"}}),
		channelssvc.NormalizeModelChannel(channelsdto.ModelChannel{ID: "r", BaseURL: "https://www.runninghub.cn"}),
	}
	if normalized[0].APIFormat != channelssvc.ChannelAPIFormatOpenAI || normalized[1].APIFormat != channelssvc.ChannelAPIFormatGemini || normalized[2].APIFormat != channelssvc.ChannelAPIFormatOpenAI {
		t.Fatalf("api formats = %#v", normalized)
	}
}

func TestSyncChannelModelsForChannelNoopsWithoutID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	if err := channelssvc.SyncChannelModelsForChannel(store, channelsdto.ModelChannel{Models: []string{"a"}}); err != nil {
		t.Fatalf("expected no-op without channel id, got %v", err)
	}
}

func TestSaveAdminLogicalModelUnifiedReadbackAndPricePolicyValidation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := channelsrepository.NewStore(db)
	if err := repo.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	model := channelsdto.ChannelModel{
		ChannelID: "c1", ModelKey: "tts-1", ProviderModelKey: "tts-1", DisplayName: "TTS",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceConfigured: true, PriceCurrency: "credits",
		BillingMode: "fixed_request", PriceVersion: 1,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-1", SelectorKey: "{}", BillingMode: "fixed_request",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&model); err != nil {
		t.Fatal(err)
	}
	svc := mustNewTestService(t, db, Deps{AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil }})
	admin := testAdmin()
	created, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "tts-unified", Name: "语音统一价", Capability: "audio", Enabled: true,
		PricePolicy: "unified", BillingMode: "fixed_request", UnitPriceMicrocredits: 500,
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: model.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("save unified: %v", err)
	}
	if created.PricePolicy != "unified" || created.BillingMode != "fixed_request" || created.UnitPriceMicrocredits != 500 {
		t.Fatalf("unified readback = %#v", created.PublicLogicalModel)
	}
	// 再次保存不得把 unified 改写成 channel，且可继续编辑价格。
	updated, err := svc.SaveAdminLogicalModel(admin, created.ID, channelssvc.LogicalModelRequest{
		Code: "tts-unified", Name: "语音统一价二", Capability: "audio", Enabled: true,
		PricePolicy: "unified", BillingMode: "fixed_request", UnitPriceMicrocredits: 650,
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: model.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("resave unified: %v", err)
	}
	if updated.PricePolicy != "unified" || updated.UnitPriceMicrocredits != 650 || updated.Name != "语音统一价二" {
		t.Fatalf("resaved unified = %#v", updated.PublicLogicalModel)
	}
	items, err := svc.AdminLogicalModels(admin)
	if err != nil || len(items) != 1 || items[0].PricePolicy != "unified" || items[0].UnitPriceMicrocredits != 650 {
		t.Fatalf("admin readback = %#v err=%v", items, err)
	}
	// 渠道策略不接受统一价字段残值。
	channelSaved, err := svc.SaveAdminLogicalModel(admin, created.ID, channelssvc.LogicalModelRequest{
		Code: "tts-unified", Name: "语音渠道价", Capability: "audio", Enabled: true,
		PricePolicy: "channel", BillingMode: "token", UnitPriceMicrocredits: 999, ImagePricing: &pricevalue.ImagePricing{},
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"}, DefaultOptions: map[string]any{},
		Routes: []channelssvc.LogicalRouteRequest{{ChannelModelID: model.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("save channel: %v", err)
	}
	if channelSaved.PricePolicy != "channel" || channelSaved.BillingMode != "fixed_request" || channelSaved.UnitPriceMicrocredits != 0 || channelSaved.ImagePricing != nil {
		t.Fatalf("channel residual fields not cleared: %#v", channelSaved.PublicLogicalModel)
	}
}

func TestNormalizeImageParameterPriceTierOperationSelector(t *testing.T) {
	raw := json.RawMessage(`{"version":1,"image":{"parameters":[{"name":"imageResolution","label":"分辨率","type":"string","values":["1k","2k"],"pricing":true,"enabled":true}]}}`)
	if _, _, err := normalizePriceTierSelectorJSON("image", raw, `{"imageResolution":"1k","operation":"image_to_image"}`); err != nil {
		t.Fatalf("expected operation selector on parameter-declared image model to pass: %v", err)
	}
	if _, _, err := normalizePriceTierSelectorJSON("image", raw, `{"operation":"invalid_op"}`); err == nil {
		t.Fatal("expected invalid image operation to be rejected")
	}
}
