package bootstrap

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	agentadapters "mfncanvas/internal/bootstrap/agentadapters"
	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentrepository "mfncanvas/internal/modules/agent/repository"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationsvc "mfncanvas/internal/modules/generation/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/config"
	pricevalue "mfncanvas/internal/shared/pricing"
)

type billingChainFixture struct {
	store       *gorm.DB
	env         *bootstrapTestEnv
	projects    canvasapp.CanvasProjects
	agent       *agentapp.Service
	userID      string
	canvasID    string
	channelID   string
	modelKey    string
	priceTierID string
	amount      int64
}

func newBillingChainFixture(t *testing.T) *billingChainFixture {
	t.Helper()
	return newBillingChainFixtureWithAmount(t, 1_000_000)
}

func newBillingChainFixtureWithAmount(t *testing.T, amount int64) *billingChainFixture {
	t.Helper()
	return newBillingChainFixtureOnStore(t, openTestStore(t), amount)
}

func newBillingChainFixtureOnStore(t *testing.T, store *gorm.DB, amount int64) *billingChainFixture {
	t.Helper()
	prevPluginDir := config.Cfg.CanvasOfficialPluginDir
	absPluginDir, err := filepath.Abs(filepath.Join("..", "..", "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	config.Cfg.CanvasOfficialPluginDir = absPluginDir
	t.Cleanup(func() { config.Cfg.CanvasOfficialPluginDir = prevPluginDir })
	env := newBootstrapTestEnv(t, store)
	ctx := canvasTestContext("u-agent-billing")
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{ID: "u-agent-billing", Username: "u-agent-billing", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.Where("id = ?", user.ID).FirstOrCreate(&user).Error; err != nil {
		t.Fatal(err)
	}
	channelID, modelKey := "ch-agent-billing", "img-billing"
	profile := channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	channelRepo := channelsrepository.NewStore(store)
	if err := channelRepo.UpsertModelChannel(channelsdto.ModelChannel{ID: channelID, Name: "计费测试渠道", Enabled: true, APIFormat: "openai"}); err != nil {
		t.Fatal(err)
	}
	priceTierID := "tier-agent-billing"
	if err := channelRepo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: channelID, ModelKey: modelKey, ProviderModelKey: "gpt-image-2", DisplayName: "计费图片模型",
		Capability: "image", Protocol: "openai-image", Enabled: true,
		PriceCurrency: billingdto.PriceCurrencyCredits, BillingMode: billingdto.BillingModeFixedRequest,
		CapabilityConfig: profileJSON,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: priceTierID, SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", ProviderModelKey: "gpt-image-2",
			BillingMode: billingdto.BillingModeFixedRequest, UnitPriceMicrocredits: amount, PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500_000},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := billingrepository.NewStore(store).AddPoolAvailable(user.ID, billingdto.CreditPoolGeneral, 100_000_000); err != nil {
		t.Fatal(err)
	}
	projects := testProjectsForEnv(env)
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-agent-billing", canvassvc.CanvasOperationsRequest{
		MutationID: "create-billing-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-agent-billing", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"计费画布"`)}}},
	}); err != nil {
		t.Fatal(err)
	}
	f := &billingChainFixture{
		store: store, env: env, projects: projects,
		userID: user.ID, canvasID: "canvas-agent-billing", channelID: channelID, modelKey: modelKey, priceTierID: priceTierID, amount: amount,
	}
	f.agent = wireAgentWithHealth(agentWiringDeps{
		Cfg:           config.Cfg,
		Store:         store,
		CanvasDocs:    f.projects.CanvasDocumentService,
		GenerationApp: env.generation,
		UsersApp:      env.users,
		ChannelsApp:   env.channels,
		SettingsApp:   env.settings,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return f
}

type stagedPayment struct {
	card       agentdto.ActionCard
	operations []map[string]any
	request    struct {
		Prompt             string
		NodeID             string
		ClientTaskID       string
		IdempotencyKey     string
		TaskType           string
		Operation          string
		Mode               string
		AgentTurnID        string
		MaxCredits         float64
		MaxGenerationTasks int
		MaxVideoSeconds    int
		PriceTier          string
		PriceVersion       int64
		ChannelID          string
		ModelKey           string
	}
	price generationapp.TaskPrice
}

func stageApprovedMediaPayment(t *testing.T, f *billingChainFixture) stagedPayment {
	t.Helper()
	return stageApprovedMediaPaymentWith(t, f, "call-billing", "计费海报", 100)
}

func stageApprovedMediaPaymentWith(t *testing.T, f *billingChainFixture, callID, prompt string, budget float64) stagedPayment {
	t.Helper()
	ctx := canvasTestContext(f.userID)
	media, err := f.agent.StagePlatformCall(ctx, f.userID, agentdto.PlatformCall{
		ProjectID: f.canvasID, ConversationID: "conv-billing", Execution: "exec-billing", CallID: callID,
		Name: "generate_image", Args: map[string]any{"prompt": prompt, "sourceNodeIds": []any{}},
		Selection: agentdto.ModelSelection{ChannelID: f.channelID, ModelKey: f.modelKey},
		Budget:    budget,
	})
	if err != nil {
		t.Fatalf("stage media: %v", err)
	}
	if media.Intent.Stage != "media" || media.Approval.State != "pending" {
		t.Fatalf("media card missing or not pending: %+v", media)
	}
	// 先确认下单前没有扣费/任务。
	var ordersBefore, tasksBefore int64
	_ = f.store.Model(&billingmodel.BillingOrder{}).Where("user_id=?", f.userID).Count(&ordersBefore).Error
	_ = f.store.Model(&generationmodel.Task{}).Where("user_id=?", f.userID).Count(&tasksBefore).Error
	if ordersBefore != 0 || tasksBefore != 0 {
		t.Fatalf("批准付费前出现账单/任务: orders=%d tasks=%d", ordersBefore, tasksBefore)
	}
	// 用生产审批状态机把媒体授权推进到 approved/ready（不在此处启动等待任务完成的上游轮询）。
	if err := agentrepository.New(f.store).DecideAction(ctx, f.userID, agentdto.ActionDecision{
		ProjectID: f.canvasID, ConversationID: "conv-billing", ApprovalID: media.Approval.ID,
		Version: media.Intent.Version, Digest: media.Intent.Digest, Key: media.Approval.ID, Decision: "approved",
	}, "approved", time.Now().UTC()); err != nil {
		t.Fatalf("approve media card: %v", err)
	}
	var cmd struct {
		Operations []map[string]any `json:"Operations"`
		Request    struct {
			Prompt             string
			NodeID             string
			ClientTaskID       string
			IdempotencyKey     string
			TaskType           string
			Operation          string
			Mode               string
			AgentTurnID        string
			MaxCredits         float64
			MaxGenerationTasks int
			MaxVideoSeconds    int
		}
		Price struct {
			Amount                 int64     `json:"amountMicrocredits"`
			ReservedAmount         int64     `json:"reservedAmountMicrocredits"`
			AuthorizedHoldLimit    int64     `json:"authorizedHoldLimitMicrocredits"`
			ChargeLimit            int64     `json:"chargeLimitMicrocredits"`
			BillingMode            string    `json:"billingMode"`
			Quantity               int64     `json:"quantity"`
			BusinessQuantity       int64     `json:"businessQuantity"`
			ExpiresAt              time.Time `json:"expiresAt"`
			Tier                   string    `json:"tier"`
			Version                int64     `json:"version"`
			Channel                string    `json:"channel"`
			Model                  string    `json:"model"`
			PricePolicy            string    `json:"pricePolicy"`
			LogicalModelID         string    `json:"logicalModelId"`
			LogicalModelRevisionID string    `json:"logicalModelRevisionId"`
		} `json:"Price"`
	}
	if err := json.Unmarshal([]byte(media.Intent.Command), &cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.Operations) == 0 || cmd.Price.Amount != f.amount || cmd.Price.Tier == "" || cmd.Request.NodeID == "" {
		t.Fatalf("冻结支付命令不完整: %+v", cmd)
	}
	out := stagedPayment{card: media, operations: cmd.Operations}
	out.request.Prompt = cmd.Request.Prompt
	out.request.NodeID = cmd.Request.NodeID
	out.request.ClientTaskID = cmd.Request.ClientTaskID
	out.request.IdempotencyKey = cmd.Request.IdempotencyKey
	out.request.TaskType = cmd.Request.TaskType
	out.request.Operation = cmd.Request.Operation
	out.request.Mode = cmd.Request.Mode
	out.request.AgentTurnID = cmd.Request.AgentTurnID
	out.request.MaxCredits = cmd.Request.MaxCredits
	out.request.MaxGenerationTasks = cmd.Request.MaxGenerationTasks
	out.request.MaxVideoSeconds = cmd.Request.MaxVideoSeconds
	out.request.PriceTier = cmd.Price.Tier
	out.request.PriceVersion = cmd.Price.Version
	out.request.ChannelID = cmd.Price.Channel
	out.request.ModelKey = cmd.Price.Model
	if out.request.Prompt == "" || out.request.IdempotencyKey == "" {
		t.Fatalf("request 字段缺失: %+v", out.request)
	}
	out.price = generationapp.TaskPrice{
		Amount: cmd.Price.Amount, ReservedAmount: cmd.Price.ReservedAmount, AuthorizedHoldLimit: cmd.Price.AuthorizedHoldLimit,
		ChargeLimit: cmd.Price.ChargeLimit, BillingMode: cmd.Price.BillingMode, Quantity: cmd.Price.Quantity,
		BusinessQuantity: cmd.Price.BusinessQuantity, ExpiresAt: cmd.Price.ExpiresAt,
		Tier: cmd.Price.Tier, Version: cmd.Price.Version, Channel: cmd.Price.Channel, Model: cmd.Price.Model,
		PricePolicy: cmd.Price.PricePolicy, LogicalModelID: cmd.Price.LogicalModelID, LogicalModelRevisionID: cmd.Price.LogicalModelRevisionID,
	}
	return out
}

func (f *billingChainFixture) createQuotedTask(staged stagedPayment, consume func(*gorm.DB) error, committed func()) (*generationsvc.CreateTaskResult, error) {
	ctx := canvasTestContext(f.userID)
	input := map[string]any{
		"mode": staged.request.Mode, "operation": staged.request.Operation, "prompt": staged.request.Prompt,
		"config":          map[string]any{"channelId": staged.request.ChannelID, "model": staged.request.ModelKey, "count": "1"},
		"referenceImages": []any{}, "referenceVideos": []any{}, "referenceAudios": []any{},
		"metadata": map[string]any{"projectId": f.canvasID, "nodeId": staged.request.NodeID, "source": "agent", "agentRunId": "run-billing"},
	}
	req := generationsvc.CreateTaskRequest{
		Type: "canvas_image", Operation: staged.request.Operation, Prompt: staged.request.Prompt, Input: input,
		Source: "agent", SourceID: f.canvasID, NodeID: staged.request.NodeID, ClientTaskID: staged.request.ClientTaskID, IdempotencyKey: staged.request.IdempotencyKey,
		Trusted: &generationsvc.TrustedTaskContext{
			Agent: true, AgentTurnID: staged.request.AgentTurnID, MaxCredits: staged.request.MaxCredits,
			MaxGenerationTasks: staged.request.MaxGenerationTasks, MaxVideoSeconds: staged.request.MaxVideoSeconds,
			MediaGeneration: true,
		},
	}
	actor := generationapp.Actor{ID: f.userID, Role: string(usersdto.UserRoleUser)}
	return f.env.generation.CreateQuotedTask(ctx, actor, req, staged.price, consume, committed)
}

func (f *billingChainFixture) consumeCard(staged stagedPayment) func(*gorm.DB) error {
	return func(tx *gorm.DB) error {
		ctx := canvasTestContext(f.userID)
		if err := agentrepository.New(f.store).ConsumePayment(ctx, tx, staged.card); err != nil {
			return err
		}
		adapter := agentadapters.CanvasAdapter{Documents: f.projects.CanvasDocumentService}
		return adapter.ApplyInUnit(ctx, tx, f.userID, f.canvasID, staged.card.Intent.ActionKey, staged.card.Intent.Revision, staged.operations)
	}
}

func countBillingRows(t *testing.T, store *gorm.DB, userID string) (tasks, orders, ledger int64) {
	t.Helper()
	_ = store.Model(&generationmodel.Task{}).Where("user_id=?", userID).Count(&tasks).Error
	_ = store.Model(&billingmodel.BillingOrder{}).Where("user_id=?", userID).Count(&orders).Error
	_ = store.Model(&billingmodel.CreditLedgerEntry{}).Where("user_id=? AND type=?", userID, billingdto.CreditLedgerReserve).Count(&ledger).Error
	return
}

func TestRealBillingReservationTaskCreateAndAuthorizationFaultInjection(t *testing.T) {
	f := newBillingChainFixture(t)
	staged := stageApprovedMediaPayment(t, f)
	accountBefore, err := billingrepository.NewStore(f.store).GetOrCreateCreditAccount(f.userID)
	if err != nil {
		t.Fatal(err)
	}
	if accountBefore.AvailableMicrocredits != 100_000_000 || accountBefore.ReservedMicrocredits != 0 {
		t.Fatalf("初始余额异常: %+v", accountBefore)
	}

	var inject atomic.Bool
	fault := errors.New("故障注入：任务写入后联合事务失败")
	inject.Store(true)
	f.store.Callback().Create().After("gorm:create").Register("test_agent_billing_fault", func(tx *gorm.DB) {
		if inject.Load() && tx.Statement != nil && tx.Statement.Table == "tasks" {
			_ = tx.AddError(fault)
		}
	})
	t.Cleanup(func() { f.store.Callback().Create().Remove("test_agent_billing_fault") })

	committed := 0
	if _, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { committed++ }); !errors.Is(err, fault) {
		t.Fatalf("故障未命中: %v", err)
	}
	tasks, orders, ledger := countBillingRows(t, f.store, f.userID)
	accountAfterRollback, _ := billingrepository.NewStore(f.store).GetOrCreateCreditAccount(f.userID)
	if tasks != 0 || orders != 0 || ledger != 0 || committed != 0 {
		t.Fatalf("回滚后残留 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, committed)
	}
	if accountAfterRollback.AvailableMicrocredits != accountBefore.AvailableMicrocredits || accountAfterRollback.ReservedMicrocredits != accountBefore.ReservedMicrocredits {
		t.Fatalf("回滚后余额变化: before=%+v after=%+v", accountBefore, accountAfterRollback)
	}
	var approvedAttempt agentmodel.ExecutionAttempt
	if err := f.store.Where("intent_id=?", staged.card.Intent.ID).First(&approvedAttempt).Error; err != nil || approvedAttempt.State != "ready" {
		t.Fatalf("回滚后授权尝试应仍可消费: %+v err=%v", approvedAttempt, err)
	}
	// 画布节点占用也必须随联合事务回滚。
	canvasAfterRollback, _, err := f.projects.CurrentUserCanvasProject(canvasTestContext(f.userID), f.canvasID)
	if err != nil {
		t.Fatal(err)
	}
	// 草稿节点在审批草稿时已真实存在；联合事务必须回滚本次“占用节点（loading/clientTaskId）”的补丁。
	statusRollback, clientRollback := nodeStatusFromProject(canvasAfterRollback, staged.request.NodeID)
	if statusRollback == "loading" || clientRollback != "" {
		t.Fatalf("回滚后节点占用残留: status=%s clientTaskId=%s canvas=%s", statusRollback, clientRollback, canvasAfterRollback)
	}
	// 第二次提交成功；并发重复消费只能一个成功，只扣一次费并广播一次。
	inject.Store(false)
	var wg sync.WaitGroup
	var successes atomic.Int32
	var broadcasts atomic.Int32
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
			if err == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	tasks, orders, ledger = countBillingRows(t, f.store, f.userID)
	if successes.Load() < 1 || tasks != 1 || orders != 1 || ledger != 1 {
		t.Fatalf("并发提交后 successes=%d tasks=%d orders=%d ledger=%d", successes.Load(), tasks, orders, ledger)
	}
	if broadcasts.Load() != 1 {
		t.Fatalf("提交广播次数=%d，期望恰好一次", broadcasts.Load())
	}
	accountAfter, _ := billingrepository.NewStore(f.store).GetOrCreateCreditAccount(f.userID)
	if accountAfter.AvailableMicrocredits != accountBefore.AvailableMicrocredits-f.amount || accountAfter.ReservedMicrocredits != f.amount {
		t.Fatalf("预占余额错误: before=%+v after=%+v", accountBefore, accountAfter)
	}
	var order billingmodel.BillingOrder
	if err := f.store.Where("user_id=?", f.userID).First(&order).Error; err != nil || order.ReservedAmountMicrocredits != f.amount || order.AmountMicrocredits != f.amount ||
		order.ChargeLimitMicrocredits != f.amount || order.AuthorizedHoldLimitMicrocredits != f.amount || order.TaskID == "" || order.AgentTurnID == "" {
		t.Fatalf("账单流水或任务绑定异常: %+v err=%v", order, err)
	}
	var task generationmodel.Task
	if err := f.store.Where("user_id=?", f.userID).First(&task).Error; err != nil || task.BillingOrderID != order.ID || task.ClientTaskID != staged.request.ClientTaskID {
		t.Fatalf("任务与账单绑定异常: %+v err=%v", task, err)
	}
	canvasAfter, _, err := f.projects.CurrentUserCanvasProject(canvasTestContext(f.userID), f.canvasID)
	statusAfter, clientAfter := nodeStatusFromProject(canvasAfter, staged.request.NodeID)
	if err != nil || statusAfter != "loading" || clientAfter != staged.request.ClientTaskID {
		t.Fatalf("提交后节点未占用: status=%s clientTaskId=%s err=%v canvas=%s", statusAfter, clientAfter, err, canvasAfter)
	}
	var attempt agentmodel.ExecutionAttempt
	if err := f.store.Where("intent_id=?", staged.card.Intent.ID).First(&attempt).Error; err != nil || attempt.State != "claimed" {
		t.Fatalf("授权消费未标记 claimed: %+v err=%v", attempt, err)
	}
	// 重复请求重放同一任务，不新增任务/订单/流水/广播。
	beforeBroadcasts := broadcasts.Load()
	if _, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) }); err != nil {
		t.Fatalf("replay failed: %v", err)
	}
	tasks2, orders2, ledger2 := countBillingRows(t, f.store, f.userID)
	if tasks2 != 1 || orders2 != 1 || ledger2 != 1 || broadcasts.Load() != beforeBroadcasts {
		t.Fatalf("重放产生重复结果 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks2, orders2, ledger2, broadcasts.Load())
	}
}

func nodeStatusFromProject(raw json.RawMessage, nodeID string) (status, clientTaskID string) {
	var payload struct {
		Nodes []struct {
			ID       string `json:"id"`
			Metadata struct {
				Status       string `json:"status"`
				ClientTaskID string `json:"clientTaskId"`
			} `json:"metadata"`
		} `json:"nodes"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return "", ""
	}
	for _, node := range payload.Nodes {
		if node.ID == nodeID {
			return node.Metadata.Status, node.Metadata.ClientTaskID
		}
	}
	return "", ""
}
