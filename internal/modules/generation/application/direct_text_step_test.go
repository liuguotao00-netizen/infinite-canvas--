package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

const directTestProtocolDigest = "sha256-direct-text-step-digest"

type directTestChannelCatalog struct {
	mu      sync.RWMutex
	pricing map[string]*billingdto.ChannelPricing
}

func (c *directTestChannelCatalog) LoadChannelPricing(_ *gorm.DB, channelID, modelKey string) (*billingdto.ChannelPricing, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	item, ok := c.pricing[channelID+"\x00"+modelKey]
	if !ok {
		return nil, billingsvc.ErrModelPriceNotConfigured
	}
	return item, nil
}

type directTestLogicalCatalog struct {
	mu      sync.RWMutex
	pricing map[string]*pricevalue.LogicalModelPricing
}

func (c *directTestLogicalCatalog) LoadLogicalModelPricing(_ *gorm.DB, logicalModelID string) (*pricevalue.LogicalModelPricing, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	item, ok := c.pricing[logicalModelID]
	if !ok {
		return nil, billingsvc.ErrModelPriceNotConfigured
	}
	return item, nil
}

type directTestUserPricing struct{}

func (directTestUserPricing) EffectiveGroupCode(_ *gorm.DB, _ string, _ time.Time) (string, string, error) {
	return "default", "", nil
}

func (directTestUserPricing) UserGroup(_ *gorm.DB, code string) (*billingdto.UserGroupPricing, error) {
	return &billingdto.UserGroupPricing{
		Code:                     kernel.FirstNonBlankRaw(code, "default"),
		RatioBasisPoints:         10_000,
		PointsPerUSDMicrocredits: 7 * billingdto.CreditScale,
		PointsPerCNYMicrocredits: billingdto.CreditScale,
	}, nil
}

// directTestTokenParser 解析 OpenAI chat.completions usage JSON 供真实 Token 计费结算测试使用。
func directTestTokenParser(body []byte, _ string) billingdto.TokenUsage {
	var envelope struct {
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || len(envelope.Usage) == 0 {
		return billingdto.TokenUsage{}
	}
	readInt := func(key string) int64 {
		switch v := envelope.Usage[key].(type) {
		case float64:
			return int64(v)
		case int64:
			return v
		}
		return 0
	}
	inTok := readInt("prompt_tokens")
	if inTok == 0 {
		inTok = readInt("input_tokens")
	}
	outTok := readInt("completion_tokens")
	if outTok == 0 {
		outTok = readInt("output_tokens")
	}
	if inTok == 0 && outTok == 0 {
		return billingdto.TokenUsage{}
	}
	return billingdto.TokenUsage{
		InputTokens:  inTok,
		OutputTokens: outTok,
		Available:    true,
	}
}

func loadDirectTextTestRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"direct-chat","version":"1.0.0","name":"DirectChat","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"direct-chat","label":"DirectChat","capabilities":["text"],"scopes":["canvas","agent"],
			"create":{"method":"POST","path":"/v1/chat/completions","body":{"model":{"$ref":"request.model"},"messages":{"$ref":"request.messages"}}},
			"agent":{"method":"POST","path":"/v1/chat/completions","body":{"model":{"$ref":"request.model"},"messages":{"$ref":"request.extra.agent.chatCompletion.messages"},"tools":{"$ref":"request.extra.agent.chatCompletion.tools"},"tool_choice":{"$ref":"request.extra.agent.chatCompletion.tool_choice"},"response_format":{"$ref":"request.extra.agent.chatCompletion.response_format"}}},
			"response":{"textPaths":["choices.0.message.content"],"resultKind":"text"},
			"agentResponse":{"textPaths":["choices.0.message.content"],"reasoningPaths":["choices.0.message.reasoning_content"],"toolCallsPath":"choices.0.message.tool_calls","toolCallIdPaths":["id"],"toolCallNamePaths":["function.name"],"toolCallArgumentsPaths":["function.arguments"]}}]}
	}`)
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	registry, err := protocol.NewRegistry()
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	if err := registry.Register(adapter); err != nil {
		t.Fatalf("register adapter: %v", err)
	}
	if err := registry.RegisterRelease("direct-chat", "1.0.0", directTestProtocolDigest, true, true, []protocol.Adapter{adapter}, nil); err != nil {
		t.Fatalf("register release: %v", err)
	}
	return registry
}

type directTestRouteSpec struct {
	routeID        string
	channelID      string
	channelName    string
	baseURL        string
	modelKey       string
	channelModelID string
	tierID         string
	enabled        bool
	capabilityJSON string
	pricePolicy    string
	logicalModelID string
	logicalCode    string
}

type directTextTestHarness struct {
	store      *gorm.DB
	svc        Service
	pricing    billingsvc.Pricing
	settlement billingsvc.SettlementSources
	logs       []generationdto.TaskLogEntry
	logsMu     sync.Mutex
	routes     []directTestRouteSpec
	channels   map[string]channelsdto.ChannelRuntime
	models     map[string]ChannelModel
	mediaData  map[string]struct {
		mime string
		data []byte
	}
}

func newDirectTextTestHarness(
	t *testing.T,
	creditsEnabled bool,
	routes []directTestRouteSpec,
	channelPrices map[string]*billingdto.ChannelPricing,
	logicalPrices map[string]*pricevalue.LogicalModelPricing,
) *directTextTestHarness {
	t.Helper()
	setTestPrivateUpstreams(t)
	store := openTestStore(t)
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	registry := loadDirectTextTestRegistry(t)

	h := &directTextTestHarness{
		store:    store,
		routes:   routes,
		channels: map[string]channelsdto.ChannelRuntime{},
		models:   map[string]ChannelModel{},
		mediaData: map[string]struct {
			mime string
			data []byte
		}{},
	}
	for _, r := range routes {
		capJSON := r.capabilityJSON
		if strings.TrimSpace(capJSON) == "" {
			capJSON = `{"version":1,"text":{"streaming":true,"thinking":{"supported":true,"levels":["off","low","medium","high"],"default":"medium"},"references":{"maxImages":8,"maxImageBytes":10485760},"contextWindowTokens":128000}}`
		}
		h.channels[r.channelID] = channelsdto.ChannelRuntime{
			ID:      r.channelID,
			Name:    kernel.FirstNonBlankRaw(r.channelName, r.channelID),
			BaseURL: r.baseURL,
			APIKey:  "sk-test-" + r.channelID,
			Enabled: r.enabled,
		}
		h.models[r.channelID+"\x00"+r.modelKey] = ChannelModel{
			ID:                   r.channelModelID,
			ChannelID:            r.channelID,
			ModelKey:             r.modelKey,
			ProviderModelKey:     r.modelKey,
			ChannelLabel:         kernel.FirstNonBlankRaw(r.channelName, r.channelID),
			Capability:           "text",
			Protocol:             "direct-chat",
			ProtocolRelease:      directTestProtocolDigest,
			Enabled:              r.enabled,
			PriceVersion:         1,
			CapabilityVersion:    1,
			CapabilityConfigJSON: capJSON,
		}
	}

	h.pricing = billingsvc.NewPricing(store, billingsvc.PricingDeps{
		Catalog:        &directTestChannelCatalog{pricing: channelPrices},
		LogicalCatalog: &directTestLogicalCatalog{pricing: logicalPrices},
		Users:          directTestUserPricing{},
		Tokens:         billingsvc.TokenUsageParserFunc(directTestTokenParser),
	})
	h.settlement = billingsvc.SettlementSources{
		IsUpstreamStatus: func(err error) bool {
			var httpErr generationsvc.ProtocolHTTPStatusError
			return errors.As(err, &httpErr)
		},
	}

	routedFromSpec := func(r directTestRouteSpec, in map[string]any) (map[string]any, *channelsvc.RoutedModel) {
		cloned := cloneTaskInput(in)
		cfg := map[string]any{}
		if origCfg, ok := in["config"].(map[string]any); ok {
			for k, v := range origCfg {
				cfg[k] = v
			}
		}
		cloned["config"] = cfg
		cfg["channelId"] = r.channelID
		cfg["model"] = r.modelKey
		cfg["providerModelKey"] = r.modelKey
		cfg["interfaceType"] = "direct-chat"
		cfg["protocolRelease"] = directTestProtocolDigest
		cfg["priceRevision"] = int64(1)
		cfg["profileRevision"] = int64(1)
		cfg["priceTierId"] = r.tierID
		cm := h.models[r.channelID+"\x00"+r.modelKey]
		return cloned, &channelsvc.RoutedModel{
			LogicalModel: channelsdto.LogicalModel{
				ID:          kernel.FirstNonBlankRaw(r.logicalModelID, "lm-direct"),
				Code:        kernel.FirstNonBlankRaw(r.logicalCode, "gpt-direct"),
				PricePolicy: kernel.FirstNonBlankRaw(r.pricePolicy, "channel"),
			},
			Revision: channelsdto.LogicalModelRevision{ID: "rev-1", LogicalModelID: kernel.FirstNonBlankRaw(r.logicalModelID, "lm-direct"), Version: 1},
			Route:    channelsdto.LogicalModelRoute{ID: r.routeID, ChannelModelID: r.channelModelID},
			ChannelModel: channelsdto.ChannelModel{
				ID: cm.ID, ChannelID: cm.ChannelID, ModelKey: cm.ModelKey, ProviderModelKey: cm.ProviderModelKey,
				ChannelLabel: cm.ChannelLabel, Capability: "text", Protocol: "direct-chat",
				ProtocolRelease: directTestProtocolDigest, Enabled: cm.Enabled,
				PriceVersion: 1, CapabilityVersion: 1, CapabilityConfigJSON: cm.CapabilityConfigJSON,
			},
			PriceTier: &channelsdto.ChannelModelPriceTier{ID: r.tierID, Enabled: true},
		}
	}

	h.svc = New(store, Deps{
		Identity: IdentityDeps{
			UserActive:       func(_ *gorm.DB, _ string) (bool, error) { return true, nil },
			LockActiveUserTx: func(_ *gorm.DB, _ string) (bool, error) { return true, nil },
		},
		Settings: SettingsDeps{
			FeatureEnabled: func(_ *gorm.DB, key string) (bool, error) {
				switch key {
				case settingssvc.FeatureCredits:
					return creditsEnabled, nil
				case settingssvc.FeatureFrontendModels:
					return true, nil
				default:
					return true, nil
				}
			},
		},
		Channels: ChannelDeps{
			GetModelChannel: func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
				ch, ok := h.channels[id]
				return ch, ok, nil
			},
			AcquireModelChannel: func(_ context.Context, _ *gorm.DB, id string, _ channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				ch, ok := h.channels[id]
				return ch, ok, nil
			},
			GetChannelModel: func(_ *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error) {
				row, ok := h.models[channelID+"\x00"+modelKey]
				return row, ok, nil
			},
			GetChannelModelByID: func(_ *gorm.DB, id string) (ChannelModel, bool, error) {
				for _, row := range h.models {
					if row.ID == id {
						return row, true, nil
					}
				}
				return ChannelModel{}, false, nil
			},
			AttachChannelModelPriceTiers: func(_ *gorm.DB, _ *ChannelModel) error { return nil },
			ResolveStoredChannelModelCapability: func(_ *gorm.DB, row ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return channelsvc.ResolveModelCapabilityConfigForProtocol(row.Protocol, row.Capability, []byte(row.CapabilityConfigJSON), row.ModelKey)
			},
			ResolveLogicalModelSelection: func(_ *gorm.DB, _ Actor, logicalModelID string, input map[string]any, _, _, _ string) (map[string]any, *channelsvc.RoutedModel, error) {
				for _, r := range h.routes {
					if r.logicalModelID == logicalModelID && r.enabled {
						resolved, routed := routedFromSpec(r, input)
						return resolved, routed, nil
					}
				}
				return input, nil, kernel.BadRequest("没有可用线路")
			},
			ResolveLogicalModelSelectionExcluding: func(_ *gorm.DB, _ Actor, logicalModelID string, input map[string]any, _, _ string, excludeRouteIDs []string) (map[string]any, *channelsvc.RoutedModel, error) {
				excluded := map[string]bool{}
				for _, id := range excludeRouteIDs {
					excluded[id] = true
				}
				for _, r := range h.routes {
					if r.logicalModelID == logicalModelID && r.enabled && !excluded[r.routeID] {
						resolved, routed := routedFromSpec(r, input)
						return resolved, routed, nil
					}
				}
				return input, nil, kernel.BadRequest("没有更多备用线路")
			},
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, _ func(string) (bool, error), _ Actor, input map[string]any, _, _ string) (map[string]any, error) {
				cfg, _ := input["config"].(map[string]any)
				chID := generationsvc.TaskConfigString(cfg, "channelId")
				mk := generationsvc.TaskConfigString(cfg, "model")
				for _, r := range h.routes {
					if r.channelID == chID && r.modelKey == mk {
						resolved, _ := routedFromSpec(r, input)
						return resolved, nil
					}
				}
				return input, kernel.BadRequest("系统渠道模型不可用")
			},
			IsDeclarativeProtocol:  func(protocolID string) (bool, error) { return protocolID == "direct-chat", nil },
			ValidateTaskCapability: func(_ *gorm.DB, _ map[string]any) error { return nil },
			ChannelMediaTransport: func(_ *gorm.DB, _ string) (*channelsvc.ReferenceMediaTransport, error) {
				return &channelsvc.ReferenceMediaTransport{}, nil
			},
		},
		Billing: BillingDeps{
			QuotePrice: h.pricing.QuoteInTx,
			QuoteModelPrice: func(tx *gorm.DB, req billingsvc.QuoteRequest) error {
				_, err := h.pricing.QuoteInTx(tx, req)
				return err
			},
			ReserveBillingForModel: func(tx *gorm.DB, req billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
				order, err := h.pricing.ReserveBillingForModelInTx(tx, req)
				if err != nil || order == nil {
					return nil, err
				}
				return BillingOrderViewFromBilling(order), nil
			},
			GetBillingOrder: func(tx *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				order, err := billingsvc.GetBillingOrder(tx, orderID)
				if err != nil || order == nil {
					return nil, err
				}
				return BillingOrderViewFromBilling(order), nil
			},
			MarkBillingRunning:          billingsvc.MarkBillingRunning,
			RecordBillingTokenUsage:     h.pricing.RecordBillingTokenUsageInTx,
			FinalizeTaskOutcomeInTx:     h.settlement.FinalizeTaskOutcomeInTx,
			LockTaskSettlementAccountTx: billingsvc.LockTaskSettlementAccountInTx,
			ApplyRouteSwitch:            h.pricing.ApplyRouteSwitchInTx,
			HeldCreditsForAgentTurn:     billingsvc.HeldCreditsForAgentTurn,
			ParseTokenUsage:             h.pricing.ParseTokenUsage,
		},
		Logs: LogDeps{
			LogUpstreamCall: func(_ context.Context, entry generationdto.TaskLogEntry) {
				h.logsMu.Lock()
				defer h.logsMu.Unlock()
				h.logs = append(h.logs, entry)
			},
		},
		Media: MediaDeps{
			LoadGenerationMedia: func(userID, resourceID string) (generationsvc.GenerationMediaObject, error) {
				item, ok := h.mediaData[resourceID]
				if !ok {
					return generationsvc.GenerationMediaObject{}, errors.New("not found")
				}
				return generationsvc.GenerationMediaObject{
					ID: resourceID, OwnerID: userID, MimeType: item.mime,
					Size: int64(len(item.data)), Ready: true, ObjectStorage: false,
				}, nil
			},
			OpenGenerationMedia: func(_ context.Context, object generationsvc.GenerationMediaObject) (io.ReadCloser, error) {
				item, ok := h.mediaData[object.ID]
				if !ok {
					return nil, errors.New("not found")
				}
				return io.NopCloser(bytes.NewReader(item.data)), nil
			},
			MediaByteLimit: func(_ *gorm.DB) (int64, error) { return 10 << 20, nil },
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
			Pool:             pool,
		},
	})
	return h
}

func assertZeroTasksAndDeltas(t *testing.T, store *gorm.DB) {
	t.Helper()
	var taskCount, deltaCount int64
	if err := store.Model(&generationmodel.Task{}).Count(&taskCount).Error; err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if err := store.Model(&generationmodel.TaskTextDelta{}).Count(&deltaCount).Error; err != nil {
		t.Fatalf("count task_text_delta: %v", err)
	}
	if taskCount != 0 || deltaCount != 0 {
		t.Fatalf("expected 0 tasks and 0 task_text_delta rows, got tasks=%d deltas=%d", taskCount, deltaCount)
	}
}

func tokenChannelPricing(channelID, modelKey, tierID string, inputPrice, outputPrice, costInput, costOutput int64) *billingdto.ChannelPricing {
	return &billingdto.ChannelPricing{
		ChannelID:     channelID,
		ModelKey:      modelKey,
		Capability:    "text",
		BillingMode:   billingdto.BillingModeToken,
		PriceCurrency: billingdto.PriceCurrencyCredits,
		PriceVersion:  1,
		Tiers: []billingdto.ChannelPriceTier{{
			ID:                           tierID,
			Name:                         tierID,
			BillingMode:                  billingdto.BillingModeToken,
			InputTokenPriceMicrocredits:  inputPrice,
			OutputTokenPriceMicrocredits: outputPrice,
			PriceConfigured:              true,
			Enabled:                      true,
			CostPricing: pricevalue.CreditCostPricing{
				Configured:                   true,
				InputTokenPriceMicrocredits:  costInput,
				OutputTokenPriceMicrocredits: costOutput,
			},
		}},
	}
}

func TestDirectTextStepStreamsInMemoryWithoutCreatingTaskOrDeltas(t *testing.T) {
	firstChunkSeen := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"先分析\"}}]}\n\n")
		flusher.Flush()
		select {
		case <-firstChunkSeen:
		case <-time.After(3 * time.Second):
			t.Error("reasoning delta was buffered instead of streaming in memory")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"问题\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"，世界\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":30}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	h := newDirectTextTestHarness(t, true, []directTestRouteSpec{{
		routeID: "route-stream-1", channelID: "ch-stream", channelName: "流式渠道",
		baseURL: server.URL, modelKey: "gpt-stream", channelModelID: "cm-stream",
		tierID: "tier-stream", enabled: true, pricePolicy: "channel", logicalModelID: "lm-stream",
	}}, map[string]*billingdto.ChannelPricing{
		"ch-stream\x00gpt-stream": tokenChannelPricing("ch-stream", "gpt-stream", "tier-stream", 10_000_000, 20_000_000, 5_000_000, 10_000_000),
	}, nil)

	if _, err := billingrepository.NewStore(h.store).AddPoolAvailable("u-stream", billingdto.CreditPoolGeneral, 50_000_000); err != nil {
		t.Fatalf("seed credits: %v", err)
	}

	type deltaEvent struct {
		kind  string
		delta string
	}
	var deltas []deltaEvent
	res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-stream"}, generationdto.DirectTextStepRequest{
		IdempotencyKey: "direct-stream-key-1",
		ClientTaskID:   "va-batch-001",
		ProjectID:      "proj-1",
		Operation:      "agent_text",
		AgentTurnID:    "turn-stream-1",
		LogicalModelID: "lm-stream",
		ThinkingLevel:  "high",
		SystemPrompt:   "你是画布助手",
		Messages:       []generationdto.DirectTextMessage{{Role: "user", Content: "打个招呼"}},
		Tools:          []map[string]any{{"type": "function", "function": map[string]any{"name": "inspect_canvas"}}},
		Config:         map[string]any{"count": "1000"},
	}, func(kind, delta string) {
		deltas = append(deltas, deltaEvent{kind: kind, delta: delta})
		if kind == "reasoning" {
			select {
			case firstChunkSeen <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatalf("ExecuteDirectTextStep: %v", err)
	}
	if res == nil || res.ErrorCode != "" || res.Error != "" {
		t.Fatalf("unexpected error result: %+v", res)
	}
	if res.Text != "你好，世界" || res.Reasoning != "先分析问题" {
		t.Fatalf("text=%q reasoning=%q", res.Text, res.Reasoning)
	}
	if res.ThinkingLevel != "high" || res.RouteID != "route-stream-1" || res.ChannelID != "ch-stream" {
		t.Fatalf("meta=%+v", res)
	}
	if len(deltas) != 4 || deltas[0] != (deltaEvent{"reasoning", "先分析"}) || deltas[1] != (deltaEvent{"reasoning", "问题"}) ||
		deltas[2] != (deltaEvent{"text", "你好"}) || deltas[3] != (deltaEvent{"text", "，世界"}) {
		t.Fatalf("deltas=%+v", deltas)
	}
	if res.TaskFacts["diagnosticId"] != "va-batch-001" {
		t.Fatalf("diagnosticId=%v, want va-batch-001", res.TaskFacts["diagnosticId"])
	}
	if res.BillingOrderID == "" || res.Billing["status"] != billingdto.BillingStatusSettled {
		t.Fatalf("billing=%+v orderID=%q", res.Billing, res.BillingOrderID)
	}

	// 强断言：tasks 与 task_text_delta 均绝对 0 行。
	assertZeroTasksAndDeltas(t, h.store)

	// 强断言：api_call_logs 归属 source="agent"、task_id=""、billing_order_id=orderID。
	if len(h.logs) != 1 {
		t.Fatalf("expected 1 api call log, got %d", len(h.logs))
	}
	if h.logs[0].Source != "agent" || h.logs[0].TaskID != "" || h.logs[0].BillingOrderID != res.BillingOrderID {
		t.Fatalf("unexpected api call log: %+v", h.logs[0])
	}
}

func TestDirectTextStepBillingReserveSettleAndSamePriceFailover(t *testing.T) {
	t.Run("reserve_settle_real_tokens_and_idempotency_guard", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"done"}}],"usage":{"prompt_tokens":1000,"completion_tokens":500}}`)
		}))
		defer server.Close()

		h := newDirectTextTestHarness(t, true, []directTestRouteSpec{{
			routeID: "r-tok-1", channelID: "ch-tok", baseURL: server.URL,
			modelKey: "gpt-tok", channelModelID: "cm-tok", tierID: "tier-tok",
			enabled: true, pricePolicy: "channel", logicalModelID: "lm-tok",
		}}, map[string]*billingdto.ChannelPricing{
			// 每百万 token：输入 1_000_000 微积分，输出 2_000_000 微积分
			// 实际用量 1000 input + 500 output => 1000 + 1000 = 2000 微积分
			"ch-tok\x00gpt-tok": tokenChannelPricing("ch-tok", "gpt-tok", "tier-tok", 1_000_000, 2_000_000, 500_000, 1_000_000),
		}, nil)
		if _, err := billingrepository.NewStore(h.store).AddPoolAvailable("u-tok", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
			t.Fatal(err)
		}

		req := generationdto.DirectTextStepRequest{
			IdempotencyKey:         "idem-tok-1",
			Operation:              "agent_text",
			AgentTurnID:            "turn-tok-1",
			MaxCreditsMicrocredits: 5_000_000,
			LogicalModelID:         "lm-tok",
			Messages:               []generationdto.DirectTextMessage{{Role: "user", Content: "hi"}},
			Config:                 map[string]any{"count": "5000"},
		}
		res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-tok"}, req, nil)
		if err != nil || res.ErrorCode != "" || res.Text != "done" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		order, err := billingsvc.GetBillingOrder(h.store, res.BillingOrderID)
		if err != nil || order == nil {
			t.Fatalf("get order: %v", err)
		}
		if order.TaskID != "" || order.Scene != billingdto.SceneAgentDirectText || order.AgentTurnID != "turn-tok-1" {
			t.Fatalf("order identity=%+v", order)
		}
		if order.Status != billingdto.BillingStatusSettled || order.InputTokens != 1000 || order.OutputTokens != 500 || order.ActualAmountMicrocredits != 2000 {
			t.Fatalf("order settlement=%+v", order)
		}
		acct, _ := billingsvc.GetOrCreateCreditAccount(h.store, "u-tok")
		if acct.ReservedMicrocredits != 0 || acct.AvailableMicrocredits != 10_000_000-2000 {
			t.Fatalf("account=%+v", acct)
		}
		assertZeroTasksAndDeltas(t, h.store)

		// 同幂等键重放必须拒绝，绝不二次发起付费调用。
		if _, replayErr := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-tok"}, req, nil); replayErr == nil {
			t.Fatal("expected conflict error on replaying settled idempotency key")
		}
	})

	t.Run("not_submitted_same_price_failover_skips_pricier_and_succeeds", func(t *testing.T) {
		var r1Calls, r2Calls, r3Calls int
		srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r1Calls++
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"model rejected before execution"}}`)
		}))
		defer srv1.Close()
		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r2Calls++
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"should-not-hit-pricier"}}]}`)
		}))
		defer srv2.Close()
		srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r3Calls++
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"failover-ok\"},\"finish_reason\":\"stop\"}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":500,\"completion_tokens\":200}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		defer srv3.Close()

		h := newDirectTextTestHarness(t, true, []directTestRouteSpec{
			{routeID: "r-1", channelID: "ch-1", baseURL: srv1.URL, modelKey: "m-1", channelModelID: "cm-1", tierID: "t-1", enabled: true, pricePolicy: "channel", logicalModelID: "lm-fo"},
			// r-2 更贵（超原授权上限），直连思考步绝不暂停且必须跳过 r-2。
			{routeID: "r-2", channelID: "ch-2", baseURL: srv2.URL, modelKey: "m-2", channelModelID: "cm-2", tierID: "t-2", enabled: true, pricePolicy: "channel", logicalModelID: "lm-fo"},
			// r-3 同价，允许无感直切成功。
			{routeID: "r-3", channelID: "ch-3", baseURL: srv3.URL, modelKey: "m-3", channelModelID: "cm-3", tierID: "t-3", enabled: true, pricePolicy: "channel", logicalModelID: "lm-fo"},
		}, map[string]*billingdto.ChannelPricing{
			"ch-1\x00m-1": tokenChannelPricing("ch-1", "m-1", "t-1", 1_000_000, 2_000_000, 500_000, 1_000_000),
			"ch-2\x00m-2": tokenChannelPricing("ch-2", "m-2", "t-2", 5_000_000, 10_000_000, 2_000_000, 4_000_000),
			"ch-3\x00m-3": tokenChannelPricing("ch-3", "m-3", "t-3", 1_000_000, 2_000_000, 400_000, 800_000),
		}, nil)
		if _, err := billingrepository.NewStore(h.store).AddPoolAvailable("u-fo", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
			t.Fatal(err)
		}

		var streamed strings.Builder
		res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-fo"}, generationdto.DirectTextStepRequest{
			IdempotencyKey: "idem-fo-1",
			Operation:      "agent_text",
			LogicalModelID: "lm-fo",
			Messages:       []generationdto.DirectTextMessage{{Role: "user", Content: "retry route"}},
			Config:         map[string]any{"count": "5000"},
		}, func(kind, delta string) {
			if kind == "text" {
				streamed.WriteString(delta)
			}
		})
		if err != nil {
			t.Fatalf("ExecuteDirectTextStep: %v", err)
		}
		if res.ErrorCode != "" || res.Text != "failover-ok" || streamed.String() != "failover-ok" {
			t.Fatalf("res=%+v streamed=%q", res, streamed.String())
		}
		if res.RouteID != "r-3" || res.ChannelID != "ch-3" {
			t.Fatalf("expected failover to r-3/ch-3, got route=%q channel=%q", res.RouteID, res.ChannelID)
		}
		if r1Calls != 1 || r2Calls != 0 || r3Calls != 1 {
			t.Fatalf("calls r1=%d r2=%d r3=%d, want 1/0/1", r1Calls, r2Calls, r3Calls)
		}
		order, _ := billingsvc.GetBillingOrder(h.store, res.BillingOrderID)
		if order.Status != billingdto.BillingStatusSettled || order.ChannelID != "ch-3" || order.ModelKey != "m-3" {
			t.Fatalf("order=%+v", order)
		}
		assertZeroTasksAndDeltas(t, h.store)
	})

	t.Run("not_submitted_all_failed_auto_refunds_without_pause", func(t *testing.T) {
		srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"invalid parameter"}}`)
		}))
		defer srv1.Close()
		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("pricier route must not be called")
		}))
		defer srv2.Close()

		h := newDirectTextTestHarness(t, true, []directTestRouteSpec{
			{routeID: "rf-1", channelID: "ch-rf1", baseURL: srv1.URL, modelKey: "m-1", channelModelID: "cm-rf1", tierID: "t-1", enabled: true, pricePolicy: "channel", logicalModelID: "lm-rf"},
			{routeID: "rf-2", channelID: "ch-rf2", baseURL: srv2.URL, modelKey: "m-2", channelModelID: "cm-rf2", tierID: "t-2", enabled: true, pricePolicy: "channel", logicalModelID: "lm-rf"},
		}, map[string]*billingdto.ChannelPricing{
			"ch-rf1\x00m-1": tokenChannelPricing("ch-rf1", "m-1", "t-1", 1_000_000, 2_000_000, 500_000, 1_000_000),
			"ch-rf2\x00m-2": tokenChannelPricing("ch-rf2", "m-2", "t-2", 9_000_000, 18_000_000, 4_000_000, 8_000_000),
		}, nil)
		if _, err := billingrepository.NewStore(h.store).AddPoolAvailable("u-rf", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
			t.Fatal(err)
		}

		res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-rf"}, generationdto.DirectTextStepRequest{
			IdempotencyKey: "idem-rf-1",
			Operation:      "agent_text",
			LogicalModelID: "lm-rf",
			Messages:       []generationdto.DirectTextMessage{{Role: "user", Content: "fail cleanly"}},
		}, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ErrorCode == "" || res.Billing["status"] != billingdto.BillingStatusRefunded {
			t.Fatalf("expected refunded failure result, got %+v", res)
		}
		order, _ := billingsvc.GetBillingOrder(h.store, res.BillingOrderID)
		if order.Status != billingdto.BillingStatusRefunded {
			t.Fatalf("order status=%q, want refunded", order.Status)
		}
		acct, _ := billingsvc.GetOrCreateCreditAccount(h.store, "u-rf")
		if acct.AvailableMicrocredits != 10_000_000 || acct.ReservedMicrocredits != 0 {
			t.Fatalf("expected full refund, account=%+v", acct)
		}
		assertZeroTasksAndDeltas(t, h.store)
	})

	t.Run("mid_stream_abort_after_send_reconciles_to_uncertain_never_refunds", func(t *testing.T) {
		var r2Calls int
		srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
			flusher.Flush()
			// 流中途出错（已吐出字节，绝不能切备线或静默退款）。
			fmt.Fprint(w, "data: {\"error\":{\"message\":\"upstream stream broken mid-flight\"}}\n\n")
			flusher.Flush()
		}))
		defer srv1.Close()
		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r2Calls++
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"must-not-retry"}}]}`)
		}))
		defer srv2.Close()

		h := newDirectTextTestHarness(t, true, []directTestRouteSpec{
			{routeID: "ru-1", channelID: "ch-ru1", baseURL: srv1.URL, modelKey: "m-1", channelModelID: "cm-ru1", tierID: "t-1", enabled: true, pricePolicy: "channel", logicalModelID: "lm-ru"},
			{routeID: "ru-2", channelID: "ch-ru2", baseURL: srv2.URL, modelKey: "m-2", channelModelID: "cm-ru2", tierID: "t-2", enabled: true, pricePolicy: "channel", logicalModelID: "lm-ru"},
		}, map[string]*billingdto.ChannelPricing{
			"ch-ru1\x00m-1": tokenChannelPricing("ch-ru1", "m-1", "t-1", 1_000_000, 2_000_000, 500_000, 1_000_000),
			"ch-ru2\x00m-2": tokenChannelPricing("ch-ru2", "m-2", "t-2", 1_000_000, 2_000_000, 500_000, 1_000_000),
		}, nil)
		if _, err := billingrepository.NewStore(h.store).AddPoolAvailable("u-ru", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
			t.Fatal(err)
		}

		var gotPartial strings.Builder
		res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-ru"}, generationdto.DirectTextStepRequest{
			IdempotencyKey: "idem-ru-1",
			Operation:      "agent_text",
			LogicalModelID: "lm-ru",
			Messages:       []generationdto.DirectTextMessage{{Role: "user", Content: "stream abort"}},
			Tools:          []map[string]any{{"type": "function", "function": map[string]any{"name": "noop"}}},
		}, func(kind, delta string) {
			if kind == "text" {
				gotPartial.WriteString(delta)
			}
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotPartial.String() != "partial" {
			t.Fatalf("partial=%q, want partial", gotPartial.String())
		}
		if r2Calls != 0 {
			t.Fatalf("must not failover after emitting partial stream, r2Calls=%d", r2Calls)
		}
		if res.ErrorCode == "" || res.Billing["status"] != billingdto.BillingStatusUncertain {
			t.Fatalf("expected uncertain result, got %+v", res)
		}
		order, _ := billingsvc.GetBillingOrder(h.store, res.BillingOrderID)
		if order.Status != billingdto.BillingStatusUncertain {
			t.Fatalf("order status=%q, want uncertain", order.Status)
		}
		acct, _ := billingsvc.GetOrCreateCreditAccount(h.store, "u-ru")
		if acct.ReservedMicrocredits <= 0 {
			t.Fatalf("uncertain order must retain reserved credits, account=%+v", acct)
		}
		assertZeroTasksAndDeltas(t, h.store)
	})

	t.Run("billing_reconcile_worker_converges_stale_direct_order", func(t *testing.T) {
		h := newDirectTextTestHarness(t, true, nil, nil, nil)
		repo := billingrepository.NewStore(h.store)
		if _, err := repo.AddPoolAvailable("u-wrk", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
			t.Fatal(err)
		}
		order, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
			ID: "bo-wrk-direct-1", UserID: "u-wrk", IdempotencyKey: "idem-wrk-1", RequestHash: "hash-wrk-1",
			ModelKey: "gpt-wrk", ChannelID: "ch-1", TierID: "t-1", Capability: "text",
			Pool: string(billingdto.CreditPoolGeneral), BillingMode: billingdto.BillingModeToken,
			ReservedAmountMicrocredits: 1_000_000, AmountMicrocredits: 1_000_000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 1_000_000,
			TaskID: "", Scene: billingdto.SceneAgentDirectText, Status: billingdto.BillingStatusReserved,
		})
		if err != nil {
			t.Fatal(err)
		}
		staleAt := time.Now().UTC().Add(-30 * time.Minute).Format(time.RFC3339)
		if err := h.store.Table("billing_orders").Where("id = ?", order.ID).Updates(map[string]any{
			"created_at": staleAt, "updated_at": staleAt,
		}).Error; err != nil {
			t.Fatal(err)
		}
		var cursor *generationrepository.BillingReconcileCursor
		h.svc.reconcileBillingOnce(context.Background(), &cursor)
		loaded, err := billingsvc.GetBillingOrder(h.store, order.ID)
		if err != nil || loaded == nil {
			t.Fatalf("load order: %v", err)
		}
		if loaded.Status != billingdto.BillingStatusUncertain || loaded.ErrorText != billingsvc.DirectTextStepStaleUncertainReason {
			t.Fatalf("expected worker reconcile to uncertain, got status=%q err=%q", loaded.Status, loaded.ErrorText)
		}
	})
}

func TestDirectTextStepMultimodalAndStructuredOutput(t *testing.T) {
	// 最小合法 1x1 PNG 字节，用于测试站内 resource:<id> 多图水合。
	pngBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2dIAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}

	var receivedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Errorf("read body: %v", readErr)
			return
		}
		if err := json.Unmarshal(raw, &receivedBody); err != nil {
			t.Errorf("unmarshal body: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"summary\":\"两帧画面包含红色与蓝色元素\",\"reviews\":[]}"}}],"usage":{"prompt_tokens":320,"completion_tokens":45}}`)
	}))
	defer server.Close()

	h := newDirectTextTestHarness(t, false, []directTestRouteSpec{{
		routeID: "r-va-1", channelID: "ch-va", baseURL: server.URL,
		modelKey: "gpt-vision", channelModelID: "cm-va", tierID: "t-va",
		enabled: true, pricePolicy: "channel", logicalModelID: "lm-va",
	}}, nil, nil)
	h.mediaData["res-frame-2"] = struct {
		mime string
		data []byte
	}{mime: "image/png", data: pngBytes}

	inlineFrame1 := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	responseFormat := map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "video_observation",
			"strict": true,
			"schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary": map[string]any{"type": "string"},
					"reviews": map[string]any{"type": "array"},
				},
				"required": []any{"summary", "reviews"},
			},
		},
	}

	res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-va"}, generationdto.DirectTextStepRequest{
		IdempotencyKey: "video-analysis:batch-1",
		ClientTaskID:   "va-batch-hash-1",
		ProjectID:      "proj-va",
		Operation:      "video_analysis",
		LogicalModelID: "lm-va",
		ThinkingLevel:  "off",
		SystemPrompt:   "请逐帧观察视频并返回 JSON",
		ResponseFormat: responseFormat,
		Messages: []generationdto.DirectTextMessage{{
			Role: "user",
			Content: []any{
				map[string]any{"type": "text", "text": "分析 0ms-4000ms 的画面"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": inlineFrame1}},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "resource:res-frame-2"}},
			},
		}},
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteDirectTextStep: %v", err)
	}
	if res == nil || res.ErrorCode != "" || res.Error != "" {
		t.Fatalf("unexpected error result: %+v", res)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.Text), &parsed); err != nil {
		t.Fatalf("structured JSON invalid (%q): %v", res.Text, err)
	}
	if parsed["summary"] != "两帧画面包含红色与蓝色元素" {
		t.Fatalf("parsed=%+v", parsed)
	}
	if res.TaskFacts["diagnosticId"] != "va-batch-hash-1" {
		t.Fatalf("diagnosticId=%v, want va-batch-hash-1", res.TaskFacts["diagnosticId"])
	}

	// 验证上游收到的请求体完整包含 response_format 与 2 张图片（含水合后的 resource:res-frame-2）。
	rf, ok := receivedBody["response_format"].(map[string]any)
	if !ok || rf["type"] != "json_schema" {
		t.Fatalf("response_format missing or wrong: %#v", receivedBody["response_format"])
	}
	msgs, _ := receivedBody["messages"].([]any)
	imageURLs := 0
	for _, rawMsg := range msgs {
		msg, _ := rawMsg.(map[string]any)
		parts, _ := msg["content"].([]any)
		for _, rawPart := range parts {
			part, _ := rawPart.(map[string]any)
			if part["type"] == "image_url" {
				imgObj, _ := part["image_url"].(map[string]any)
				urlStr, _ := imgObj["url"].(string)
				if strings.HasPrefix(urlStr, "data:image/png;base64,") {
					imageURLs++
				}
			}
		}
	}
	if imageURLs != 2 {
		t.Fatalf("expected 2 hydrated data:image/png URLs in upstream payload, got %d (messages=%#v)", imageURLs, msgs)
	}
	assertZeroTasksAndDeltas(t, h.store)
}

func TestDirectTextStepTypedRequestAvoidsRepeatedDBLookups(t *testing.T) {
	var receivedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &receivedBody)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"typed-ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer server.Close()

	h := newDirectTextTestHarness(t, true, []directTestRouteSpec{{
		routeID: "r-typed-1", channelID: "ch-typed", baseURL: server.URL,
		modelKey: "gpt-typed", channelModelID: "cm-typed", tierID: "t-typed",
		enabled: true, pricePolicy: "channel", logicalModelID: "lm-typed",
	}}, map[string]*billingdto.ChannelPricing{
		"ch-typed\x00gpt-typed": tokenChannelPricing("ch-typed", "gpt-typed", "t-typed", 1_000_000, 2_000_000, 500_000, 1_000_000),
	}, nil)
	if _, err := billingrepository.NewStore(h.store).AddPoolAvailable("u-typed", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
		t.Fatal(err)
	}

	var channelLookups, channelModelLookups, tierLookups int
	origAcquireChannel := h.svc.deps.Channels.AcquireModelChannel
	origGetModel := h.svc.deps.Channels.GetChannelModel
	origAttachTiers := h.svc.deps.Channels.AttachChannelModelPriceTiers
	h.svc.deps.Channels.AcquireModelChannel = func(ctx context.Context, store *gorm.DB, id string, opts channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
		channelLookups++
		return origAcquireChannel(ctx, store, id, opts)
	}
	h.svc.deps.Channels.GetChannelModel = func(store *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error) {
		channelModelLookups++
		return origGetModel(store, channelID, modelKey)
	}
	h.svc.deps.Channels.AttachChannelModelPriceTiers = func(store *gorm.DB, row *ChannelModel) error {
		tierLookups++
		return origAttachTiers(store, row)
	}

	// 强类型字段请求，验证零 JSON 往返、AcquireModelChannel 仅 1 次、不重复查 ChannelModel/PriceTiers。
	res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-typed"}, generationdto.DirectTextStepRequest{
		IdempotencyKey: "idem-typed-1",
		LogicalModelID: "lm-typed",
		SystemPrompt:   "强类型系统提示词",
		Messages: []generationdto.DirectTextMessage{
			{Role: "user", Content: "请返回 typed-ok"},
		},
		Tools: []map[string]any{
			{"type": "function", "function": map[string]any{"name": "ping", "parameters": map[string]any{"type": "object"}}},
		},
		TextOptions: &generationdto.DirectTextOptions{ThinkingLevel: "low"},
		Config:      map[string]any{"count": "100"},
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteDirectTextStep typed: %v", err)
	}
	if res == nil || res.ErrorCode != "" || res.Text != "typed-ok" || res.ThinkingLevel != "low" || res.BillingOrderID == "" {
		t.Fatalf("unexpected typed result: %+v", res)
	}
	if channelLookups != 1 {
		t.Fatalf("GetModelChannel calls = %d, want 1 (eliminated redundant lookups)", channelLookups)
	}
	if channelModelLookups != 0 || tierLookups != 0 {
		t.Fatalf("routed direct step must reuse routed ChannelModel/PriceTiers without extra DB lookups: model=%d tiers=%d", channelModelLookups, tierLookups)
	}
	if msgs, _ := receivedBody["messages"].([]any); len(msgs) != 2 {
		t.Fatalf("upstream messages = %#v, want system + user", receivedBody["messages"])
	}
}
