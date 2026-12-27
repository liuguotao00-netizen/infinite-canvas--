package bootstrap

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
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
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// TestCoreBusinessWithoutAgentStartup 使用不装配 Agent、不启动 Agent worker 的真实业务栈验证：
// 普通画布编辑、素材上传、手动生成任务与真实计费预占/账本完整可用，而不是通过隐藏 UI 或返回 503 伪装。
func TestCoreBusinessWithoutAgentStartup(t *testing.T) {
	prevPluginDir := config.Cfg.CanvasOfficialPluginDir
	prevDataDir := config.Cfg.DataDir
	absPluginDir, err := filepath.Abs(filepath.Join("..", "..", "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	config.Cfg.CanvasOfficialPluginDir = absPluginDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() {
		config.Cfg.CanvasOfficialPluginDir = prevPluginDir
		config.Cfg.DataDir = prevDataDir
	})

	store := openTestStore(t)
	// 关键：只构造业务核心应用栈，不调用 wireAgent，也不注册 agent-recovery / agent-cleanup worker。
	env := newBootstrapTestEnv(t, store)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{ID: "u-core-no-agent", Username: "u-core-no-agent", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.Where("id = ?", user.ID).FirstOrCreate(&user).Error; err != nil {
		t.Fatal(err)
	}
	channelID, modelKey := "ch-core-no-agent", "img-core"
	profile := channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2")
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	channelRepo := channelsrepository.NewStore(store)
	if err := channelRepo.UpsertModelChannel(channelsdto.ModelChannel{ID: channelID, Name: "普通业务渠道", Enabled: true, APIFormat: "openai"}); err != nil {
		t.Fatal(err)
	}
	if err := channelRepo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: channelID, ModelKey: modelKey, ProviderModelKey: "gpt-image-2", DisplayName: "普通图片模型",
		Capability: "image", Protocol: "openai-image", Enabled: true,
		PriceCurrency: billingdto.PriceCurrencyCredits, BillingMode: billingdto.BillingModeFixedRequest,
		CapabilityConfig: profileJSON,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-core", SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", ProviderModelKey: "gpt-image-2",
			BillingMode: billingdto.BillingModeFixedRequest, UnitPriceMicrocredits: 500_000, PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 200_000},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := billingrepository.NewStore(store).AddPoolAvailable(user.ID, billingdto.CreditPoolGeneral, 20_000_000); err != nil {
		t.Fatal(err)
	}

	ctx := canvasTestContext(user.ID)
	projects := testProjectsForEnv(env)
	// 关键：普通业务栈不注入任何 Agent 读/写端口（无活动查询、占用守卫与清理回调）。
	projects.AgentActivity = nil
	projects.AgentBusy = nil
	projects.AgentPurge = nil
	// 1) 普通画布编辑：创建画布并新增节点，不依赖 Agent。
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-core", canvassvc.CanvasOperationsRequest{
		MutationID: "core-create-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-core", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"普通画布"`)}}},
	}); err != nil {
		t.Fatalf("普通画布创建失败: %v", err)
	}
	nodeRaw, _ := json.Marshal(map[string]any{"id": "node-manual", "type": "text", "title": "普通编辑节点", "metadata": map[string]any{"content": "hello"}})
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-core", canvassvc.CanvasOperationsRequest{
		MutationID: "core-create-node", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: nodeRaw}},
	}); err != nil {
		t.Fatalf("普通画布编辑失败: %v", err)
	}
	rawProject, meta, err := projects.CurrentUserCanvasProject(ctx, "canvas-core")
	if err != nil || meta.Revision != 2 || !strings.Contains(string(rawProject), "node-manual") {
		t.Fatalf("普通画布编辑结果错误: revision=%d raw=%s err=%v", meta.Revision, rawProject, err)
	}

	// 2) 普通上传：写入真实资源并读取原始内容。
	uploadCtx := userssvc.WithUser(context.Background(), usersdto.AuthUser{ID: user.ID, Username: user.Username, Role: usersdto.UserRoleUser})
	stored, err := env.storage.UploadUserResourceContext(uploadCtx, user.ID, "note.txt", "text/plain", []byte("plain upload"), "core-upload-1", 0, 0, 0)
	if err != nil || stored.ID == "" {
		t.Fatalf("普通上传失败: %+v err=%v", stored, err)
	}
	resource, err := env.storage.GetReadyResource(user.ID, stored.ID)
	if err != nil || resource.ID != stored.ID || resource.Status != "ready" {
		t.Fatalf("上传资源不可用: %+v err=%v", resource, err)
	}

	// 3) 手动生成：不经过 Agent 直接调用统一生成用例，创建任务、预占积分并写账本流水。
	actor := generationapp.Actor{ID: user.ID, Role: string(usersdto.UserRoleUser)}
	input := map[string]any{
		"mode": "image", "operation": "image", "prompt": "手动生成测试",
		"config":          map[string]any{"channelId": channelID, "model": modelKey, "count": "1"},
		"referenceImages": []any{}, "referenceVideos": []any{}, "referenceAudios": []any{},
	}
	created, err := env.generation.CreateTask(context.Background(), actor, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Operation: "image", Prompt: "手动生成测试", Input: input,
		Source: "canvas", SourceID: "canvas-core", NodeID: "node-manual", ClientTaskID: "manual-client-task-1", IdempotencyKey: "manual-task-key-1",
	})
	if err != nil || created == nil || created.Task.ID == "" {
		t.Fatalf("手动生成创建失败: %+v err=%v", created, err)
	}
	// 4) 账单与余额：真实预占、账本流水和任务/账单关联均完整。
	var task generationmodel.Task
	if err := store.Where("id = ?", created.Task.ID).First(&task).Error; err != nil || task.UserID != user.ID || task.BillingOrderID == "" {
		t.Fatalf("手动任务或账单绑定缺失: %+v err=%v", task, err)
	}
	var order billingmodel.BillingOrder
	if err := store.Where("id = ?", task.BillingOrderID).First(&order).Error; err != nil || order.UserID != user.ID || order.Status != billingdto.BillingStatusRunning || order.TaskID != task.ID || order.ReservedAmountMicrocredits != 500_000 {
		t.Fatalf("账单预占异常: %+v err=%v", order, err)
	}
	var ledger int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).Where("user_id = ? AND type = ? AND billing_order_id = ?", user.ID, billingdto.CreditLedgerReserve, order.ID).Count(&ledger).Error; err != nil || ledger != 1 {
		t.Fatalf("账本流水数量=%d err=%v", ledger, err)
	}
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(user.ID)
	if err != nil || account.AvailableMicrocredits != 19_500_000 || account.ReservedMicrocredits != 500_000 {
		t.Fatalf("手动生成预占余额异常: %+v err=%v", account, err)
	}
	// 5) 无 Agent 装配时 sync-status 投影为空且不报错；删除画布不被 Agent 端口阻塞。
	status, err := projects.CanvasSyncStatus(ctx, "canvas-core")
	if err != nil || status.Revision != 2 || status.Agent != nil || !status.Exists {
		t.Fatalf("无 Agent 栈 sync-status 异常: %+v err=%v", status, err)
	}
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-core-delete", canvassvc.CanvasOperationsRequest{
		MutationID: "core-create-delete-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-core-delete", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"待删除画布"`)}}},
	}); err != nil {
		t.Fatalf("创建待删除画布失败: %v", err)
	}
	if err := projects.DeleteCurrentUserCanvasProject(ctx, "canvas-core-delete"); err != nil {
		t.Fatalf("无 Agent 栈删除画布失败: %v", err)
	}
	if status, err := projects.CanvasSyncStatus(ctx, "canvas-core-delete"); err != nil || status.Exists {
		t.Fatalf("画布删除未生效: %+v err=%v", status, err)
	}
	// 确保没有 Agent 专属数据被普通业务创建，证明业务不依赖 Agent。
	for _, table := range []string{"agent_runs", "agent_action_intents", "agent_waiting_calls"} {
		var count int64
		if err := store.Table(table).Where("user_id = ?", user.ID).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("普通业务不应依赖或创建 %s: count=%d err=%v", table, count, err)
		}
	}
}
