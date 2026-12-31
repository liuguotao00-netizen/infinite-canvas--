package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func imageUsagePricingJSON(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(pricevalue.ImagePricing{
		InputPriceMicrocredits: 500_000,
		FreeInputImages:        0,
		OutputTiers: []pricevalue.ImagePriceTier{
			{MaxPixels: 1_000_000, UnitPriceMicrocredits: 2_000_000},
			{MaxPixels: 0, UnitPriceMicrocredits: 4_000_000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCanvasImageSuccessRecordsRealUsageAndSettlesByPixels(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "image-usage-success", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: 10_000_000,
		ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 2, RequestHash: "image-usage-success",
	}, 20_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-image-usage", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image",
		InputJSON: `{"config":{"size":"512x512","count":1}}`,
	})
	result := map[string]any{
		"mode":     "image",
		"response": json.RawMessage(`{"data":[{"url":"https://example.test/a.png"},{"url":"https://example.test/b.png"}]}`),
		"media": []any{
			map[string]any{"mediaType": "image", "url": "https://example.test/a.png"},
			map[string]any{"mediaType": "image", "url": "https://example.test/b.png"},
		},
	}
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(t.Context(), task, "worker-test", result, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if storedTask.Status != taskstate.TaskStatusSucceeded {
		t.Fatalf("task=%+v", storedTask)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusSettled {
		t.Fatalf("canvas_image order must settle with recorded usage: %#v", storedOrder)
	}
	if strings.TrimSpace(storedOrder.ImageUsageJSON) == "" || !storedOrder.UsageAvailable {
		t.Fatalf("image usage evidence missing: %#v", storedOrder)
	}
	// 2 张 512x512（<=1MP 档 2 积分/张） = 4 积分。
	if storedOrder.Quantity != 2 || storedOrder.ActualAmountMicrocredits != 4_000_000 {
		t.Fatalf("image actual = %#v", storedOrder)
	}
}

func TestCanvasImageWithDifferentOutputPixelsSettlesEachPixelTier(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "image-usage-pixels", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		ReservedAmountMicrocredits: 12_000_000, AmountMicrocredits: 12_000_000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: 12_000_000,
		ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 2, RequestHash: "image-usage-pixels",
	}, 20_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-image-pixels", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image-2",
		InputJSON: `{"config":{"size":"1024x1024","count":2}}`,
	})
	usage := billingdto.ImageBillingUsage{
		InputImages: 0,
		Outputs: []billingdto.ImageOutputUsage{
			{Index: 0, Width: 512, Height: 512},
			{Index: 1, Width: 1024, Height: 1024},
		},
		Source: "canvas_image",
	}
	usageRaw, _ := json.Marshal(usage)
	order.ImageUsageJSON = string(usageRaw)
	if err := store.Table("billing_orders").Where("id = ?", order.ID).Update("image_usage_json", string(usageRaw)).Error; err != nil {
		t.Fatal(err)
	}
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(t.Context(), task, "worker-test", map[string]any{"mode": "image", "media": []any{map[string]any{"mediaType": "image", "url": "https://example.test/x.png"}}}, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	// 512x512 -> 2 积分；1024x1024 (1,048,576 > 1,000,000) -> 第二档 4 积分；合计 6 积分。
	if storedOrder.Status != billingdto.BillingStatusSettled || storedOrder.Quantity != 2 || storedOrder.ActualAmountMicrocredits != 6_000_000 {
		t.Fatalf("different pixel tiers order = %#v", storedOrder)
	}
}

func TestCanvasImageMissingUsageEvidenceMarksUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "image-usage-missing", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: 10_000_000,
		ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 1, RequestHash: "image-usage-missing",
	}, 20_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-image-missing", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image-3",
		InputJSON: `{"config":{"count":1}}`,
	})
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(t.Context(), task, "worker-test", map[string]any{"mode": "image"}, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusUncertain || storedOrder.ErrorText == "" {
		t.Fatalf("missing image usage must be uncertain: %#v", storedOrder)
	}
}

// TestImageUsage429AutoRefundAndCanRetryVs502AndTimeoutUncertain 验证域一核心契约：
// 1. 按量计费图片模型（BillingModeImageUsage）遇到 HTTP 429 同步拒单：
//   - 不触发 ReceiptAdapter 回执反查；
//   - markProviderDispatchRejected 将 sending 回退至 pending；
//   - 直连渠道任务（LogicalModelID == ""）同样上报 429 渠道熔断；
//   - 账单 100% 自动退款（refunded），预占算力全额退回，且 taskFacts.CanRetry == true。
//
// 2. 遇到 HTTP 502 或传输断连/超时：
//   - ProviderDispatchState 固化为 unknown；
//   - 账单严格保持 uncertain 待核对，且 taskFacts.CanRetry == false。
func TestImageUsage429AutoRefundAndCanRetryVs502AndTimeoutUncertain(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })

	store := testdb.OpenTestDB(t)
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	var receiptHits atomic.Int32
	var mode atomic.Value // "429" | "502" | "timeout"
	mode.Store("429")
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1")
		if path == "/receipt" {
			receiptHits.Add(1)
			http.Error(w, "unexpected receipt lookup", http.StatusNotFound)
			return
		}
		switch mode.Load().(string) {
		case "429":
			w.Header().Set("Retry-After", "15")
			http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
		case "502":
			http.Error(w, `{"error":"bad gateway"}`, http.StatusBadGateway)
		case "timeout":
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
			server.CloseClientConnections()
		}
	}))
	t.Cleanup(server.Close)

	adapter := &declarativeProtocolStub{
		meta: protocol.Metadata{
			ID: "img-429-decl", Version: "1.0.0", Enabled: true, Execution: "declarative",
			Categories: []protocol.Capability{protocol.CapabilityImage},
			Poll:       "/poll/{{taskId}}",
		},
		createSpec: func(req protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: "POST", Path: "/create", ContentType: "application/json", Body: map[string]any{"prompt": req.Prompt}}, nil
		},
		parseCreate: func([]byte) (protocol.CreateResult, error) {
			return protocol.CreateResult{TaskID: "up-never", Status: protocol.StatusPending}, nil
		},
		receipt: &protocol.ReceiptPolicy{},
		buildReceipt: func(req protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: "GET", Path: "/receipt"}, nil
		},
		parseReceipt: func([]byte) (protocol.ReceiptResult, error) {
			return protocol.ReceiptResult{}, errors.New("receipt unavailable")
		},
	}
	// 测试过程禁止 RetryableReceiptLookup 在 502/断连时睡眠 10s：将尝试次数验证收束或对 502/timeout 用无回执协议测纯派发终态。
	noReceiptAdapter := &declarativeProtocolStub{
		meta:        adapter.meta,
		createSpec:  adapter.createSpec,
		parseCreate: adapter.parseCreate,
	}
	noReceiptAdapter.meta.ID = "img-no-receipt-decl"
	registry, err := protocol.NewRegistry(adapter, noReceiptAdapter)
	if err != nil {
		t.Fatal(err)
	}

	settlement := billingsvc.SettlementSources{
		SuccessfulCreate: func(*gorm.DB, string) (bool, error) { return false, nil },
		IsUpstreamStatus: func(err error) bool {
			var status generationsvc.ProtocolHTTPStatusError
			return errors.As(err, &status) && !taskstate.IsDefinitiveRejectionStatus(status.StatusCode)
		},
	}
	var cbChannelID string
	var cbStatus int
	var cbRetryAfter time.Duration
	svc := New(store, Deps{
		Runtime: RuntimeDeps{
			Pool:             pool,
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
		Channels: ChannelDeps{
			RecordRouteUpstreamFailure: func(_ context.Context, channelID, _ string, statusCode int, _ string, retryAfter time.Duration) {
				cbChannelID, cbStatus, cbRetryAfter = channelID, statusCode, retryAfter
			},
		},
		Billing: BillingDeps{
			GetBillingOrder: func(tx *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				ord, err := billingrepository.NewStore(tx).GetBillingOrder(orderID)
				if err != nil || ord == nil {
					return nil, err
				}
				return &generationdto.BillingOrderView{
					ID: ord.ID, Status: ord.Status,
					AmountMicrocredits:         ord.AmountMicrocredits,
					ReservedAmountMicrocredits: ord.ReservedAmountMicrocredits,
					ActualAmountMicrocredits:   ord.ActualAmountMicrocredits,
					RefundedAmountMicrocredits: ord.RefundedAmountMicrocredits,
				}, nil
			},
			LockTaskSettlementAccountTx:  billingsvc.LockTaskSettlementAccountInTx,
			FinalizeTaskOutcomeInTx:      settlement.FinalizeTaskOutcomeInTx,
			BillingFailureRequiresReview: settlement.BillingFailureRequiresReview,
		},
		Logs: LogDeps{LogUpstreamCall: func(context.Context, generationdto.TaskLogEntry) {}},
	})

	t.Run("429 on image_usage auto refunds and sets canRetry=true without receipt lookup", func(t *testing.T) {
		mode.Store("429")
		receiptHits.Store(0)
		order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u-429-img", IdempotencyKey: "idem-429-img", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
			ReservedAmountMicrocredits: 4_000_000, AmountMicrocredits: 4_000_000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 4_000_000,
			ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 1, RequestHash: "hash-429-img",
		}, 4_000_000)
		lease := time.Now().Add(time.Minute)
		task := createRunningGenerationTask(t, store, generationdto.Task{
			ID: "task-429-img", UserID: "u-429-img", Type: "canvas_image",
			BillingOrderID:        order.ID,
			LeaseOwner:            "worker-429",
			LeaseExpiresAt:        &lease,
			ProviderSubmitKey:     "submit-429-img",
			ProviderDispatchState: generationdto.ProviderDispatchPending,
			InputJSON:             `{"mode":"image","config":{"channelId":"ch-direct-1","model":"gpt-image-1"}}`,
		})
		ctx := channelsvc.WithProtocolRegistry(context.Background(), registry)
		ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task, LeaseOwner: "worker-429"})
		input := channelsvc.Input{
			Mode: "image", Prompt: "cat",
			Config: channelsvc.Config{ChannelID: "ch-direct-1", BaseURL: server.URL, APIKey: "k", Model: "gpt-image-1", InterfaceType: "img-429-decl"},
		}
		_, _, createErr := svc.executeDeclarativeProtocolCreate(store, ctx, input, adapter)
		if createErr == nil {
			t.Fatal("expected 429 error from executeDeclarativeProtocolCreate")
		}
		if !taskstate.IsDefinitiveUnsubmittedError(createErr) {
			t.Fatalf("createErr must satisfy IsDefinitiveUnsubmittedError: %T %v", createErr, createErr)
		}
		if receiptHits.Load() != 0 {
			t.Fatalf("429 definitive rejection must NOT trigger receipt lookup, hits=%d", receiptHits.Load())
		}
		svc.recordTaskRouteUpstreamFailure(ctx, task, createErr)
		if cbChannelID != "ch-direct-1" || cbStatus != 429 || cbRetryAfter != 15*time.Second {
			t.Fatalf("direct channel task must report 429 circuit break: ch=%q status=%d retryAfter=%v", cbChannelID, cbStatus, cbRetryAfter)
		}
		_ = svc.failUnifiedTask(ctx, task, "worker-429", createErr)

		storedOrder, err := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if err != nil || storedOrder == nil {
			t.Fatal(err)
		}
		if storedOrder.Status != billingdto.BillingStatusRefunded || storedOrder.RefundedAmountMicrocredits != 4_000_000 {
			t.Fatalf("expected 429 image_usage order refunded 4_000_000, got %+v", storedOrder)
		}
		account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount("u-429-img")
		if err != nil {
			t.Fatal(err)
		}
		if account.AvailableMicrocredits != 4_000_000 || account.ReservedMicrocredits != 0 {
			t.Fatalf("expected full credit hold released to available=4_000_000 reserved=0, got %+v", account)
		}
		storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
		facts := taskFactsForOutput(*storedTask)
		if facts == nil || !facts.CanRetry || facts.SubmissionOutcome != billingdto.SubmissionOutcomeNotSubmitted || facts.TaskSubmitted {
			t.Fatalf("expected taskFacts.CanRetry=true SubmissionOutcome=not_submitted, got %+v", facts)
		}
	})

	for _, sub := range []struct {
		name string
		kind string
	}{
		{name: "502 keeps uncertain and canRetry=false", kind: "502"},
		{name: "connection drop keeps uncertain and canRetry=false", kind: "timeout"},
	} {
		t.Run(sub.name, func(t *testing.T) {
			mode.Store(sub.kind)
			userID := "u-" + sub.kind + "-img"
			order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
				UserID: userID, IdempotencyKey: "idem-" + sub.kind, Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
				ReservedAmountMicrocredits: 4_000_000, AmountMicrocredits: 4_000_000,
				ChargeLimitSet: true, ChargeLimitMicrocredits: 4_000_000,
				ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 1, RequestHash: "hash-" + sub.kind,
			}, 4_000_000)
			lease := time.Now().Add(time.Minute)
			task := createRunningGenerationTask(t, store, generationdto.Task{
				ID: "task-" + sub.kind + "-img", UserID: userID, Type: "canvas_image",
				BillingOrderID:        order.ID,
				LeaseOwner:            "worker-" + sub.kind,
				LeaseExpiresAt:        &lease,
				ProviderSubmitKey:     "submit-" + sub.kind,
				ProviderDispatchState: generationdto.ProviderDispatchPending,
				InputJSON:             `{"mode":"image","config":{"channelId":"ch-direct-1","model":"gpt-image-1"}}`,
			})
			ctx := channelsvc.WithProtocolRegistry(context.Background(), registry)
			ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task, LeaseOwner: "worker-" + sub.kind})
			input := channelsvc.Input{
				Mode: "image", Prompt: "cat",
				Config: channelsvc.Config{ChannelID: "ch-direct-1", BaseURL: server.URL, APIKey: "k", Model: "gpt-image-1", InterfaceType: "img-no-receipt-decl"},
			}
			_, _, createErr := svc.executeDeclarativeProtocolCreate(store, ctx, input, noReceiptAdapter)
			if createErr == nil {
				t.Fatalf("expected %s error", sub.kind)
			}
			_ = svc.failUnifiedTask(ctx, task, "worker-"+sub.kind, createErr)

			storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
			if storedOrder.Status != billingdto.BillingStatusUncertain {
				t.Fatalf("%s must keep billing order uncertain, got %+v", sub.kind, storedOrder)
			}
			storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
			if storedTask.ProviderDispatchState != generationdto.ProviderDispatchUnknown {
				t.Fatalf("%s must solidify dispatch state as unknown, got %q", sub.kind, storedTask.ProviderDispatchState)
			}
			facts := taskFactsForOutput(*storedTask)
			if facts == nil || facts.CanRetry || facts.SubmissionOutcome != billingdto.SubmissionOutcomeUnknown {
				t.Fatalf("expected taskFacts.CanRetry=false SubmissionOutcome=unknown, got %+v", facts)
			}
		})
	}
}
