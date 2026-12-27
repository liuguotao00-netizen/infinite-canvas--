package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func createVideoTokenChannel(t *testing.T, f *logicalPricingFixture) (string, string) {
	t.Helper()
	channelRepo := channelsrepository.NewStore(f.env.store)
	if err := channelRepo.UpsertModelChannel(channelsdto.ModelChannel{ID: "video-ch", Name: "视频渠道", APIFormat: "openai", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	profile := channelssvc.DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-token")
	profile.Video.Duration = channelssvc.VideoDurationConfig{Selection: "range", Min: 1, Max: 15, Step: 1, Default: 5}
	profile.Video.Ratios = []string{"16:9"}
	profile.Video.DefaultRatio = "16:9"
	profile.Video.Resolutions = []string{"720p"}
	profile.Video.DefaultResolution = "720p"
	profile.Video.Operations = []string{"text_to_video", "image_to_video"}
	profile.Video.DefaultOperation = "text_to_video"
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	modelKey := "video-token-model"
	if err := channelRepo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: "video-ch", ModelKey: modelKey, ProviderModelKey: "veo-token", DisplayName: "视频 Token 模型",
		Capability: "video", Protocol: "gemini-veo", Enabled: true,
		PriceCurrency: billingdto.PriceCurrencyCredits, BillingMode: billingdto.BillingModeToken,
		CapabilityConfig: profileJSON,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "video-token-tier", SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", ProviderModelKey: "veo-token",
			BillingMode: billingdto.BillingModeToken, OutputTokenPriceMicrocredits: 1_000_000,
			PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 500_000},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	row, found, err := channelRepo.GetChannelModel("video-ch", modelKey)
	if err != nil || !found {
		t.Fatalf("video channel model: found=%v err=%v", found, err)
	}
	return row.ChannelID, row.ModelKey
}

func createVideoTokenLogicalModel(t *testing.T, f *logicalPricingFixture, code, policy string) *channelssvc.AdminLogicalModel {
	t.Helper()
	channelID, modelKey := "video-ch", "video-token-model"
	row, found, err := channelsrepository.NewStore(f.env.store).GetChannelModel(channelID, modelKey)
	if err != nil || !found {
		t.Fatalf("video channel model missing: %v", err)
	}
	req := channelssvc.LogicalModelRequest{
		Code: code, Name: code, Capability: "video", Enabled: true, PricePolicy: policy,
		SourceChannelModelID: row.ID,
	}
	if policy == "unified" {
		req.BillingMode = billingdto.BillingModeToken
		req.OutputPriceMicrocredits = 1_000_000
	}
	created, err := f.env.channels.SaveAdminLogicalModel(f.admin, "", req)
	if err != nil {
		t.Fatalf("create logical model %s/%s: %v", code, policy, err)
	}
	return created
}

func videoTokenTaskRequest(modelID, idem string, trusted *generationsvc.TrustedTaskContext) generationsvc.CreateTaskRequest {
	return generationsvc.CreateTaskRequest{
		LogicalModelID: modelID, Type: "canvas_video", Operation: "text_to_video", Prompt: "五秒视频",
		Source: "agent", SourceID: "proj-video", NodeID: "node-video", ClientTaskID: "client-" + idem, IdempotencyKey: idem,
		Input: map[string]any{
			"mode": "video", "operation": "text_to_video", "prompt": "五秒视频",
			"config":          map[string]any{"videoSeconds": "5", "vquality": "720p", "size": "16:9"},
			"referenceImages": []any{}, "referenceVideos": []any{}, "referenceAudios": []any{},
		},
		Trusted: trusted,
	}
}

func countVideoTokenRows(t *testing.T, db *gorm.DB, userID string) (tasks, orders int64) {
	t.Helper()
	_ = db.Model(&generationmodel.Task{}).Where("user_id = ?", userID).Count(&tasks).Error
	_ = db.Model(&billingmodel.BillingOrder{}).Where("user_id = ?", userID).Count(&orders).Error
	return
}

func TestVideoTokenHoldBufferBillingAndRollbackDualPricing(t *testing.T) {
	for _, policy := range []string{"channel", "unified"} {
		t.Run(policy, func(t *testing.T) {
			f := newLogicalPricingFixture(t)
			createVideoTokenChannel(t, f)
			model := createVideoTokenLogicalModel(t, f, "video-hold-"+policy, policy)
			ctx := context.Background()

			quote, err := f.env.generation.QuoteTask(ctx, f.user, videoTokenTaskRequest(model.ID, "quote-"+policy, nil))
			if err != nil {
				t.Fatalf("quote video token: %v", err)
			}
			if quote.Amount != 108_000 || quote.ReservedAmount != 118_800 || quote.ChargeLimit != 108_000 || quote.AuthorizedHoldLimit < 118_800 {
				t.Fatalf("金额语义分离错误: %+v", quote)
			}
			if quote.PricePolicy != policy || quote.BillingMode != billingdto.BillingModeToken || quote.BusinessQuantity != 5 {
				t.Fatalf("计价来源/规格未冻结: %+v", quote)
			}

			// 1) 充足预算 + 可覆盖冻结额：成功建单，预占 118800、预计 108000；
			// Token 按量计费（文本与视频）统一按本轮 Agent 剩余硬预算（MaxCredits=100 → 100_000_000）作为消费上限。
			consumed := 0
			created, err := f.env.generation.CreateQuotedTask(ctx, f.user, videoTokenTaskRequest(model.ID, "ok-"+policy, &generationsvc.TrustedTaskContext{
				Agent: true, AgentTurnID: "turn-hold-" + policy, MaxCredits: 100, MediaGeneration: true,
			}), quote, func(tx *gorm.DB) error {
				if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
					return errors.New("授权消费必须在事务内")
				}
				consumed++
				return nil
			}, nil)
			if err != nil || created == nil || created.Task.ID == "" || consumed != 1 {
				t.Fatalf("视频 Token 缓冲预占建单失败: created=%+v consumed=%d err=%v", created, consumed, err)
			}
			_, order := f.orderForTask(t, created.Task.ID)
			if order.ReservedAmountMicrocredits != 118_800 || order.AmountMicrocredits != 108_000 ||
				order.ChargeLimitMicrocredits != 100_000_000 || order.AuthorizedHoldLimitMicrocredits != 118_800 ||
				!order.ChargeLimitSet || order.BillingMode != billingdto.BillingModeToken || order.PricePolicy != policy ||
				order.CostAmountMicrocredits != 54_000 {
				t.Fatalf("订单金额/成本快照错误: %+v", order)
			}
			account, err := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
			if err != nil {
				t.Fatal(err)
			}
			if account.ReservedMicrocredits != 118_800 || account.AvailableMicrocredits != 100_000_000-118_800 {
				t.Fatalf("预占余额错误: %+v", account)
			}
			// 终态回滚：未用预占释放，余额恢复且订单置 refunded。
			if _, err := billingrepository.NewStore(f.env.store).RefundBillingAtomic(order.ID, "终态回滚", billingdto.CreditLedgerEntry{
				UserID: f.userID, Type: billingdto.CreditLedgerRefund, Pool: order.Pool, Model: order.ModelKey, Note: "终态回滚",
			}); err != nil {
				t.Fatalf("终态回滚失败: %v", err)
			}
			accountAfter, _ := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
			refunded, _ := billingrepository.NewStore(f.env.store).GetBillingOrder(order.ID)
			if accountAfter.ReservedMicrocredits != 0 || accountAfter.AvailableMicrocredits != 100_000_000 || refunded.Status != billingdto.BillingStatusRefunded || refunded.RefundedAmountMicrocredits != 118_800 {
				t.Fatalf("终态回滚余额未释放: account=%+v order=%+v", accountAfter, refunded)
			}

			// 2) 失败回滚：授权消费回调失败时预占/订单/任务整体回滚。
			beforeTasks, beforeOrders := countVideoTokenRows(t, f.env.store, f.userID)
			fault := errors.New("授权消费失败")
			if _, err := f.env.generation.CreateQuotedTask(ctx, f.user, videoTokenTaskRequest(model.ID, "rollback-"+policy, &generationsvc.TrustedTaskContext{
				Agent: true, AgentTurnID: "turn-rollback-" + policy, MaxCredits: 100, MediaGeneration: true,
			}), quote, func(*gorm.DB) error { return fault }, nil); !errors.Is(err, fault) {
				t.Fatalf("消费回调故障未命中: %v", err)
			}
			afterTasks, afterOrders := countVideoTokenRows(t, f.env.store, f.userID)
			accountRollback, _ := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
			if afterTasks != beforeTasks || afterOrders != beforeOrders || accountRollback.ReservedMicrocredits != 0 || accountRollback.AvailableMicrocredits != 100_000_000 {
				t.Fatalf("失败回滚残留: tasks=%d/%d orders=%d/%d account=%+v", beforeTasks, afterTasks, beforeOrders, afterOrders, accountRollback)
			}

			// 3) 预算不足：冻结需求 118800 超过轮次上限 100000，必须在授权消费前拒绝。
			consumed = 0
			_, err = f.env.generation.CreateQuotedTask(ctx, f.user, videoTokenTaskRequest(model.ID, "budget-low-"+policy, &generationsvc.TrustedTaskContext{
				Agent: true, AgentTurnID: "turn-low-" + policy, MaxCredits: 0.1, MediaGeneration: true,
			}), quote, func(*gorm.DB) error { consumed++; return nil }, nil)
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded || consumed != 0 {
				t.Fatalf("预算不足应消费前拒绝: err=%v consumed=%d", err, consumed)
			}
			afterTasks, afterOrders = countVideoTokenRows(t, f.env.store, f.userID)
			if afterTasks != beforeTasks || afterOrders != beforeOrders {
				t.Fatalf("预算拒绝残留 tasks=%d orders=%d", afterTasks, afterOrders)
			}

			// 4) 授权冻结上限不足：历史上限只覆盖报价 108000，无法覆盖含缓冲预占 118800，消费前拒绝。
			lowLimit := quote
			lowLimit.AuthorizedHoldLimit = 108_000
			consumed = 0
			if _, err := f.env.generation.CreateQuotedTask(ctx, f.user, videoTokenTaskRequest(model.ID, "hold-low-"+policy, &generationsvc.TrustedTaskContext{
				Agent: true, AgentTurnID: "turn-holdlow-" + policy, MaxCredits: 100, MediaGeneration: true,
			}), lowLimit, func(*gorm.DB) error { consumed++; return nil }, nil); err == nil || consumed != 0 {
				t.Fatalf("冻结上限不足应消费前拒绝: err=%v consumed=%d", err, consumed)
			}
			afterTasks, afterOrders = countVideoTokenRows(t, f.env.store, f.userID)
			accountReject, _ := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
			if afterTasks != beforeTasks || afterOrders != beforeOrders || accountReject.ReservedMicrocredits != 0 || accountReject.AvailableMicrocredits != 100_000_000 {
				t.Fatalf("冻结上限拒绝残留 tasks=%d orders=%d account=%+v", afterTasks, afterOrders, accountReject)
			}
			// 5) 过期授权在消费前拒绝。
			expired := quote
			past := time.Now().UTC().Add(-time.Minute)
			expired.ExpiresAt = past
			if _, err := f.env.generation.CreateQuotedTask(ctx, f.user, videoTokenTaskRequest(model.ID, "expired-"+policy, &generationsvc.TrustedTaskContext{
				Agent: true, AgentTurnID: "turn-expired-" + policy, MaxCredits: 100, MediaGeneration: true,
			}), expired, func(*gorm.DB) error { consumed++; return nil }, nil); err == nil || consumed != 0 {
				t.Fatalf("过期授权应拒绝: err=%v consumed=%d", err, consumed)
			}
		})
	}
}
