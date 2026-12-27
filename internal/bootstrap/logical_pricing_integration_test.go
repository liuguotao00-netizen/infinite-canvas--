package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/config"
	pricevalue "mfncanvas/internal/shared/pricing"
	taskstate "mfncanvas/internal/shared/taskstate"

	"gorm.io/gorm"
)

type logicalPricingFixture struct {
	env       *bootstrapTestEnv
	admin     channelsapp.Actor
	user      generationapp.Actor
	userID    string
	channelA  string
	channelB  string
	modelKeyA string
	modelKeyB string
	tierA     string
	tierB     string
	server    *httptest.Server
}

func newLogicalPricingFixture(t *testing.T) *logicalPricingFixture {
	t.Helper()
	return newLogicalPricingFixtureOnStore(t, openTestStore(t))
}

// newLogicalPricingFixtureOnStore 允许锁序契约测试复用同一真实装配结构，但注入独立 SQLite/隔离 PostgreSQL schema 的 store。
func newLogicalPricingFixtureOnStore(t *testing.T, store *gorm.DB) *logicalPricingFixture {
	t.Helper()
	prevPluginDir := config.Cfg.CanvasOfficialPluginDir
	prevPrivate := config.Cfg.AllowedPrivateUpstreamHosts
	absPluginDir, err := filepath.Abs(filepath.Join("..", "..", "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	config.Cfg.CanvasOfficialPluginDir = absPluginDir
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost,::1"
	t.Cleanup(func() {
		config.Cfg.CanvasOfficialPluginDir = prevPluginDir
		config.Cfg.AllowedPrivateUpstreamHosts = prevPrivate
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	t.Cleanup(server.Close)
	env := newBootstrapTestEnv(t, store)
	if err := settingssvc.SaveFeatureAvailability(store, settingssvc.FeatureAvailability{
		CreditsEnabled: true, FrontendModelsEnabled: true, PluginCenterEnabled: false, SystemPluginsVisibleToUsers: true,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, row := range []usersmodel.User{
		{ID: "lp-admin", Username: "lp-admin", Role: usersdto.UserRoleAdmin, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
		{ID: "lp-user", Username: "lp-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.Where("id = ?", row.ID).FirstOrCreate(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("lp-user", billingdto.CreditPoolGeneral, 100_000_000); err != nil {
		t.Fatal(err)
	}
	channelRepo := channelsrepository.NewStore(store)
	for _, ch := range []channelsdto.ModelChannel{
		{ID: "lp-ch-a", Name: "渠道A", APIFormat: "openai", BaseURL: server.URL, APIKey: "k", Enabled: true},
		{ID: "lp-ch-b", Name: "渠道B", APIFormat: "openai", BaseURL: server.URL, APIKey: "k", Enabled: true},
	} {
		if err := channelRepo.UpsertModelChannel(ch); err != nil {
			t.Fatal(err)
		}
	}
	f := &logicalPricingFixture{
		env: env, admin: channelsapp.Actor{ID: "lp-admin", Role: "admin"}, user: generationapp.Actor{ID: "lp-user", Role: "user"},
		userID: "lp-user", channelA: "lp-ch-a", channelB: "lp-ch-b", modelKeyA: "lp-m-a", modelKeyB: "lp-m-b",
		tierA: "lp-tier-a", tierB: "lp-tier-b", server: server,
	}
	profile, err := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("chat-completion", "text", "gpt-5"))
	if err != nil {
		t.Fatal(err)
	}
	f.createChannelModel(t, f.channelA, f.modelKeyA, f.tierA, 8_000_000, 5_000_000, profile)
	f.createChannelModel(t, f.channelB, f.modelKeyB, f.tierB, 12_000_000, 7_000_000, profile)
	return f
}

func (f *logicalPricingFixture) createChannelModel(t *testing.T, channelID, modelKey, tierID string, sale, cost int64, profile json.RawMessage) {
	t.Helper()
	_, err := f.env.channels.AdminCreateChannelModel(f.admin, channelID, channelssvc.AdminChannelModelSaveInput{
		ModelKey: modelKey, ProviderModelKey: "gpt-5", DisplayName: modelKey, Capability: "text", Protocol: "chat-completion", Enabled: true,
		PriceCurrency: "credits", BillingMode: "fixed_request", CapabilityConfig: profile,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			ID: tierID, Name: "默认", BillingMode: "fixed_request", UnitPriceMicrocredits: sale, PriceConfigured: true, Enabled: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: cost},
		}},
	})
	if err != nil {
		t.Fatalf("create channel model %s/%s: %v", channelID, modelKey, err)
	}
}

func (f *logicalPricingFixture) createLogicalModel(t *testing.T, code, policy string, price int64, priorityA, priorityB int) *channelssvc.AdminLogicalModel {
	t.Helper()
	req := channelssvc.LogicalModelRequest{
		Code: code, Name: code, Capability: "text", Enabled: true, PricePolicy: policy,
		BillingMode: "fixed_request", UnitPriceMicrocredits: price,
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "text"},
		DefaultOptions: map[string]any{},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: f.channelModelID(t, f.channelA, f.modelKeyA), Enabled: true, Priority: priorityA, Weight: 100},
			{ChannelModelID: f.channelModelID(t, f.channelB, f.modelKeyB), Enabled: true, Priority: priorityB, Weight: 100},
		},
	}
	created, err := f.env.channels.SaveAdminLogicalModel(f.admin, "", req)
	if err != nil {
		t.Fatalf("save logical model %s: %v", code, err)
	}
	return created
}

func (f *logicalPricingFixture) channelModelID(t *testing.T, channelID, modelKey string) string {
	t.Helper()
	row, found, err := channelsrepository.NewStore(f.env.store).GetChannelModel(channelID, modelKey)
	if err != nil || !found {
		t.Fatalf("channel model %s/%s missing: found=%v err=%v", channelID, modelKey, found, err)
	}
	return row.ID
}

func (f *logicalPricingFixture) createTask(t *testing.T, logicalModelID, idem string) *generationsvc.CreateTaskResult {
	t.Helper()
	created, err := f.env.generation.CreateTask(context.Background(), f.user, generationsvc.CreateTaskRequest{
		LogicalModelID: logicalModelID, Type: "canvas_text", Operation: "chat", Prompt: "hello",
		Source: "canvas", SourceID: "proj", NodeID: "node-1", ClientTaskID: "client-" + idem, IdempotencyKey: idem,
		Input: map[string]any{"mode": "text", "operation": "chat", "prompt": "hello", "config": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return created
}

func (f *logicalPricingFixture) orderForTask(t *testing.T, taskID string) (generationdto.Task, billingdto.BillingOrder) {
	t.Helper()
	task, err := generationrepository.NewStore(f.env.store).GetTask(taskID)
	if err != nil || task == nil {
		t.Fatalf("load task %s: task=%v err=%v", taskID, task, err)
	}
	order, err := billingrepository.NewStore(f.env.store).GetBillingOrder(task.BillingOrderID)
	if err != nil || order == nil {
		t.Fatalf("load order %s: order=%v err=%v", task.BillingOrderID, order, err)
	}
	return *task, *order
}

func (f *logicalPricingFixture) runWorkerUntil(t *testing.T, timeout time.Duration, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_ = f.env.generation.RunTaskWorker(ctx)
	}()
	defer func() {
		cancel()
		<-finished
	}()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("worker condition timed out")
}

func (f *logicalPricingFixture) ledgerCount(t *testing.T, orderID string, ledgerType billingdto.CreditLedgerType, reservedDelta int64) int64 {
	t.Helper()
	var count int64
	query := f.env.store.Model(&billingmodel.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", orderID, ledgerType)
	if reservedDelta != 0 {
		query = query.Where("reserved_delta_microcredits = ?", reservedDelta)
	}
	if err := query.Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func TestLogicalUnifiedQuoteTaskFreezesLogicalPriceForAgentAuthorization(t *testing.T) {
	f := newLogicalPricingFixture(t)
	unified := f.createLogicalModel(t, "lp-quote-unified", "unified", 10_000_000, 100, 50)
	buildReq := func() generationsvc.CreateTaskRequest {
		return generationsvc.CreateTaskRequest{
			LogicalModelID: unified.ID, Type: "canvas_text", Operation: "chat", Prompt: "hello",
			Source: "agent", SourceID: "proj", NodeID: "node-1", ClientTaskID: "client-quote", IdempotencyKey: "lp-quote-unified-key",
			Input: map[string]any{"mode": "text", "operation": "chat", "prompt": "hello", "config": map[string]any{}},
		}
	}
	price, err := f.env.generation.QuoteTask(context.Background(), f.user, buildReq())
	if err != nil {
		t.Fatalf("quote task: %v", err)
	}
	if price.Amount != 10_000_000 || price.Tier != unified.ID || price.Channel != "" || price.Model != "lp-quote-unified" || price.Version <= 0 {
		t.Fatalf("unified task price = %#v", price)
	}
	created, err := f.env.generation.CreateQuotedTask(context.Background(), f.user, buildReq(), price, func(*gorm.DB) error { return nil }, nil)
	if err != nil {
		t.Fatalf("create quoted task: %v", err)
	}
	_, order := f.orderForTask(t, created.Task.ID)
	if order.PricePolicy != "unified" || order.AmountMicrocredits != 10_000_000 || order.TierID != unified.ID || order.PriceVersion != price.Version {
		t.Fatalf("quoted unified order = %#v", order)
	}
}

func TestLogicalDualPricingAdminCatalogQuoteReserveAndSettlement(t *testing.T) {
	f := newLogicalPricingFixture(t)
	unified := f.createLogicalModel(t, "lp-unified", "unified", 10_000_000, 100, 50)
	if unified.PricePolicy != "unified" || unified.BillingMode != "fixed_request" || unified.UnitPriceMicrocredits != 10_000_000 {
		t.Fatalf("unified admin readback = %#v", unified)
	}
	// 再次保存（修改名称）不得把 unified 静默覆写为 channel。
	updated, err := f.env.channels.SaveAdminLogicalModel(f.admin, unified.ID, channelssvc.LogicalModelRequest{
		Code: "lp-unified", Name: "统一价模型", Capability: "text", Enabled: true, PricePolicy: "unified",
		BillingMode: "fixed_request", UnitPriceMicrocredits: 10_000_000,
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "text"}, DefaultOptions: map[string]any{},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: f.channelModelID(t, f.channelA, f.modelKeyA), Enabled: true, Priority: 100, Weight: 100},
			{ChannelModelID: f.channelModelID(t, f.channelB, f.modelKeyB), Enabled: true, Priority: 50, Weight: 100},
		},
	})
	if err != nil {
		t.Fatalf("resave unified: %v", err)
	}
	if updated.PricePolicy != "unified" || updated.UnitPriceMicrocredits != 10_000_000 || updated.Name != "统一价模型" {
		t.Fatalf("resaved unified = %#v", updated)
	}
	adminList, err := f.env.channels.AdminLogicalModels(f.admin)
	if err != nil || len(adminList) != 1 || adminList[0].PricePolicy != "unified" || adminList[0].UnitPriceMicrocredits != 10_000_000 {
		t.Fatalf("admin list = %#v err=%v", adminList, err)
	}
	channel := f.createLogicalModel(t, "lp-channel", "channel", 0, 100, 50)
	publicModels, err := f.env.channels.PublicLogicalModelsForUser(f.admin, nil)
	if err != nil {
		t.Fatal(err)
	}
	byCode := map[string]channelssvc.PublicLogicalModel{}
	for _, item := range publicModels {
		byCode[item.Code] = item
	}
	unifiedPublic := byCode["lp-unified"]
	if unifiedPublic.PricePolicy != "unified" || unifiedPublic.PricingMode != "unified" || unifiedPublic.DisplayPrice == nil || *unifiedPublic.DisplayPrice != 10_000_000 {
		t.Fatalf("unified public = %#v", unifiedPublic)
	}
	channelPublic := byCode["lp-channel"]
	if channelPublic.PricePolicy != "channel" || len(channelPublic.PriceTiers) == 0 {
		t.Fatalf("channel public = %#v", channelPublic)
	}
	// 渠道策略目录展示所有启用线路的有效售价档（A=8、B=12）。
	if len(channelPublic.PriceTiers) != 2 {
		t.Fatalf("channel public tiers = %#v", channelPublic.PriceTiers)
	}
	prices := map[int64]bool{}
	for _, tier := range channelPublic.PriceTiers {
		prices[tier.UnitPriceMicrocredits] = true
	}
	if !prices[8_000_000] || !prices[12_000_000] {
		t.Fatalf("channel public tier prices = %#v", channelPublic.PriceTiers)
	}
	// 报价：统一价两条线路都为 10；渠道价报当前线路 A=8。
	unifiedQuote, err := f.env.channels.QuoteLogicalModel(f.userID, unified.ID, channelssvc.ModelRequestIntent{Capability: "text", Operation: "chat"})
	if err != nil || unifiedQuote.AmountMicrocredits != 10_000_000 || unifiedQuote.ChannelID != "" || unifiedQuote.ModelKey != "" {
		t.Fatalf("unified quote = %#v err=%v", unifiedQuote, err)
	}
	channelQuote, err := f.env.channels.QuoteLogicalModel(f.userID, channel.ID, channelssvc.ModelRequestIntent{Capability: "text", Operation: "chat"})
	if err != nil || channelQuote.AmountMicrocredits != 8_000_000 {
		t.Fatalf("channel quote = %#v err=%v", channelQuote, err)
	}
	// 预占与结算：统一价任务按月售价 10 预占、成本 5；渠道价任务按 8 预占、成本 5。
	unifiedTask := f.createTask(t, unified.ID, "lp-unified-task")
	_, unifiedOrder := f.orderForTask(t, unifiedTask.Task.ID)
	if unifiedOrder.PricePolicy != "unified" || unifiedOrder.AmountMicrocredits != 10_000_000 || unifiedOrder.ReservedAmountMicrocredits != 10_000_000 ||
		!unifiedOrder.CostPricing.Configured || unifiedOrder.CostPricing.UnitPriceMicrocredits != 5_000_000 || unifiedOrder.ChannelID != f.channelA {
		t.Fatalf("unified order = %#v", unifiedOrder)
	}
	channelTask := f.createTask(t, channel.ID, "lp-channel-task")
	_, channelOrder := f.orderForTask(t, channelTask.Task.ID)
	if channelOrder.PricePolicy != "channel" || channelOrder.AmountMicrocredits != 8_000_000 || channelOrder.ReservedAmountMicrocredits != 8_000_000 ||
		!channelOrder.CostPricing.Configured || channelOrder.CostPricing.UnitPriceMicrocredits != 5_000_000 || channelOrder.ChannelID != f.channelA {
		t.Fatalf("channel order = %#v", channelOrder)
	}
	// 结算按各自订单快照实收，成本快照独立保留。
	for _, id := range []string{unifiedOrder.ID, channelOrder.ID} {
		if err := f.env.store.Transaction(func(tx *gorm.DB) error {
			return f.env.settlement.FinalizeTaskOutcomeInTx(tx, id, billingdto.TaskSettlementOutcome{
				Status:   billingdto.TaskOutcomeSucceeded,
				Evidence: billingdto.SettlementEvidence{Delivered: true},
			})
		}); err != nil {
			t.Fatalf("finalize %s: %v", id, err)
		}
	}
	_, settledUnified := f.orderForTask(t, unifiedTask.Task.ID)
	_, settledChannel := f.orderForTask(t, channelTask.Task.ID)
	if settledUnified.Status != billingdto.BillingStatusSettled || settledUnified.ActualAmountMicrocredits != 10_000_000 || settledUnified.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("settled unified = %#v", settledUnified)
	}
	if settledChannel.Status != billingdto.BillingStatusSettled || settledChannel.ActualAmountMicrocredits != 8_000_000 || settledChannel.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("settled channel = %#v", settledChannel)
	}
	account, err := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
	if err != nil || account.AvailableMicrocredits != 82_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account = %#v err=%v", account, err)
	}
}

func TestLogicalUnifiedRouteSwitchKeepsUserPriceAndUpdatesCostEndToEnd(t *testing.T) {
	f := newLogicalPricingFixture(t)
	unified := f.createLogicalModel(t, "lp-switch-unified", "unified", 10_000_000, 100, 50)
	created := f.createTask(t, unified.ID, "lp-switch-unified-task")
	_, initialOrder := f.orderForTask(t, created.Task.ID)
	if initialOrder.AmountMicrocredits != 10_000_000 || initialOrder.ChannelID != f.channelA || initialOrder.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("initial unified order = %#v", initialOrder)
	}
	// 线路 A 在任务执行前停用，worker 确认未提交上游后切换到 B 并以 B 成本执行成功。
	if err := f.env.store.Model(&channelsmodel.ChannelModel{}).Where("channel_id = ? AND model_key = ?", f.channelA, f.modelKeyA).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	f.env.channels.InvalidateCatalog()
	f.runWorkerUntil(t, 10*time.Second, func() bool {
		task, _ := f.orderForTask(t, created.Task.ID)
		return task.Status == taskstate.TaskStatusSucceeded
	})
	task, order := f.orderForTask(t, created.Task.ID)
	if task.RouteID != unified.Routes[1].ID || task.ChannelModelID != unified.Routes[1].ChannelModelID {
		t.Fatalf("task route not switched: %#v", task)
	}
	if order.Status != billingdto.BillingStatusSettled || order.AmountMicrocredits != 10_000_000 || order.ActualAmountMicrocredits != 10_000_000 ||
		order.PriceVersion != initialOrder.PriceVersion || order.TierID != initialOrder.TierID ||
		order.ChannelID != f.channelB || order.CostPricing.UnitPriceMicrocredits != 7_000_000 {
		t.Fatalf("switched unified order = %#v (initial version=%d)", order, initialOrder.PriceVersion)
	}
	var attempts int64
	if err := f.env.store.Model(&generationmodel.RouteAttempt{}).Where("task_id = ? AND route_id = ?", task.ID, unified.Routes[0].ID).Count(&attempts).Error; err != nil || attempts != 1 {
		t.Fatalf("route attempt count=%d err=%v", attempts, err)
	}
	account, _ := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
	if account.AvailableMicrocredits != 90_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account = %#v", account)
	}
}

func TestLogicalChannelRouteSwitchOverCapFailsFastAndRefundsWithoutPause(t *testing.T) {
	f := newLogicalPricingFixture(t)
	// channel 模式：A(8) 优先、B(12) 备用；A 不可用后备线 B 超出原授权上限 8，直接终止切线并保留原失败全额退款，绝不暂停。
	channel := f.createLogicalModel(t, "lp-switch-channel", "channel", 0, 100, 50)
	created := f.createTask(t, channel.ID, "lp-switch-channel-cap")
	if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
		Where("channel_id = ? AND model_key = ?", f.channelA, f.modelKeyA).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	f.env.channels.InvalidateCatalog()
	f.runWorkerUntil(t, 10*time.Second, func() bool {
		task, _ := f.orderForTask(t, created.Task.ID)
		return task.Status == taskstate.TaskStatusFailed
	})
	finalTask, finalOrder := f.orderForTask(t, created.Task.ID)
	if finalTask.Status != taskstate.TaskStatusFailed || finalTask.RouteID != channel.Routes[0].ID {
		t.Fatalf("over-cap task should fail on original route without switching: %#v", finalTask)
	}
	if finalOrder.ChannelID != f.channelA || finalOrder.Status != billingdto.BillingStatusRefunded ||
		finalOrder.RefundedAmountMicrocredits != 8_000_000 {
		t.Fatalf("over-cap failed order must be fully refunded: %#v", finalOrder)
	}
	account, _ := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
	if account.AvailableMicrocredits != 100_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("over-cap refunded account = %#v", account)
	}
}

func TestLogicalChannelRouteSwitchReverseReleasesHoldAndKeepsApprovedLimit(t *testing.T) {
	f := newLogicalPricingFixture(t)
	// B(12) 优先，A(8) 备用：B 停用后同步原地自动切到 A、释放 4 预占并正常结算，原授权上限 12 保留。
	reverse := f.createLogicalModel(t, "lp-switch-channel-reverse", "channel", 0, 50, 100)
	reverseTask := f.createTask(t, reverse.ID, "lp-switch-channel-reverse-task")
	_, reverseInitial := f.orderForTask(t, reverseTask.Task.ID)
	if reverseInitial.AmountMicrocredits != 12_000_000 || reverseInitial.ChannelID != f.channelB {
		t.Fatalf("reverse initial order = %#v", reverseInitial)
	}
	if err := f.env.store.Model(&channelsmodel.ChannelModel{}).Where("channel_id = ? AND model_key = ?", f.channelB, f.modelKeyB).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	f.env.channels.InvalidateCatalog()
	f.runWorkerUntil(t, 10*time.Second, func() bool {
		task, _ := f.orderForTask(t, reverseTask.Task.ID)
		return task.Status == taskstate.TaskStatusSucceeded
	})
	reverseFinalTask, reverseOrder := f.orderForTask(t, reverseTask.Task.ID)
	if reverseFinalTask.RouteID != reverse.Routes[1].ID || reverseOrder.ChannelID != f.channelA ||
		reverseOrder.AmountMicrocredits != 8_000_000 || reverseOrder.ActualAmountMicrocredits != 8_000_000 ||
		reverseOrder.CostPricing.UnitPriceMicrocredits != 5_000_000 || reverseOrder.ChargeLimitMicrocredits != 12_000_000 ||
		reverseOrder.AuthorizedHoldLimitMicrocredits != 12_000_000 {
		t.Fatalf("reverse switched task=%#v order=%#v", reverseFinalTask, reverseOrder)
	}
	if count := f.ledgerCount(t, reverseOrder.ID, billingdto.CreditLedgerRefund, -4_000_000); count != 1 {
		t.Fatalf("release refund ledger count=%d", count)
	}
	account, _ := billingrepository.NewStore(f.env.store).GetOrCreateCreditAccount(f.userID)
	if account.AvailableMicrocredits != 92_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("reverse settled account = %#v", account)
	}
}

func TestLogicalRouteSwitchRejectsExpiredAgentTurnBudget(t *testing.T) {
	f := newLogicalPricingFixture(t)
	unified := f.createLogicalModel(t, "lp-switch-budget-exp", "unified", 10_000_000, 100, 50)
	turnID := "turn-route-budget-exp"
	expires := time.Now().UTC().Add(10 * time.Minute)
	run := agentmodel.AgentRun{
		ID: "run-" + turnID, UserID: f.userID, ProjectID: "proj", ConversationID: "conv-" + turnID,
		Status: agentdto.RunStatusRunning, IdempotencyKey: "run-" + turnID, RequestHash: "hash",
		AgentTurnID: turnID, MaxCredits: 12, MaxSteps: 5, BudgetExpiresAt: &expires,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := f.env.store.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	created, err := f.env.generation.CreateTask(context.Background(), f.user, generationsvc.CreateTaskRequest{
		LogicalModelID: unified.ID, Type: "canvas_text", Operation: "chat", Prompt: "hello",
		Source: "agent", SourceID: "proj", NodeID: "node-1", ClientTaskID: "client-lp-switch-budget", IdempotencyKey: "lp-switch-budget-task",
		Input: map[string]any{"mode": "text", "operation": "chat", "prompt": "hello", "config": map[string]any{}},
		Trusted: &generationsvc.TrustedTaskContext{
			Agent: true, AgentTurnID: turnID, MaxCredits: 12, MediaGeneration: false,
		},
	})
	if err != nil {
		t.Fatalf("create turn task: %v", err)
	}
	// 轮次预算已过期且主线不可用：必须拒绝切线并直接失败退款，绝不暂停。
	if err := f.env.store.Model(&agentmodel.AgentRun{}).Where("id = ?", run.ID).
		Update("budget_expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
		Where("channel_id = ? AND model_key = ?", f.channelA, f.modelKeyA).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	f.env.channels.InvalidateCatalog()
	f.runWorkerUntil(t, 10*time.Second, func() bool {
		task, _ := f.orderForTask(t, created.Task.ID)
		return task.Status == taskstate.TaskStatusFailed
	})
	finalTask, finalOrder := f.orderForTask(t, created.Task.ID)
	if finalTask.RouteID != unified.Routes[0].ID || finalOrder.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("expired turn budget must prevent switch and refund: task=%#v order=%#v", finalTask, finalOrder)
	}
}
