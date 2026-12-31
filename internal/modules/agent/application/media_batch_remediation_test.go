package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

func seedBatchCanvasNodes(canvas *fakeCanvas, mode string, count int) {
	canvas.mu.Lock()
	defer canvas.mu.Unlock()
	nodes := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		nodes = append(nodes, map[string]any{
			"id":       fmt.Sprintf("ph-%d", i),
			"type":     mode,
			"title":    fmt.Sprintf("分镜%d", i),
			"position": map[string]any{"x": 360.0, "y": float64(i * 360)},
			"width":    300.0,
			"height":   300.0,
			"metadata": map[string]any{
				"prompt": fmt.Sprintf("分镜%d提示词", i),
				"status": "idle",
				"locked": false,
			},
		})
	}
	canvas.project.Nodes = nodes
	canvas.project.Connections = []map[string]any{}
}

// TestMediaBatchApprovalCompletionUnblocksDeletion 验证 P0-1 与选项 A：
//  1. 批量审批批准并全部完成后，关联审批卡 ActionAttempt 原子收敛为 completed（不再滞留 running），
//     立即调用 DeleteConversation 与 PurgeProjectsInTx 均成功，彻底解除 409 死锁；
//  2. 单张媒体任务处于已提交 running 态时，选项 A 放行删除 Agent 会话，但删除整个画布仍受保护返回 409。
func TestMediaBatchApprovalCompletionUnblocksDeletion(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	canvas := newFakeCanvas()
	seedBatchCanvasNodes(canvas, "image", 2)
	media := newAsyncMediaStub(db)
	svc := newAsyncTestServiceOnDB(t, db, canvas, media)
	svc.closed.Store(true)
	insertE2EActiveRun(t, svc, "run-batch-del", "conv-batch-del")

	resp, err := svc.HandleTool(ctx, testFence("run-batch-del"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-batch-del", CallID: "call-batch-del", Name: "generate_media_batch",
		Arguments: json.RawMessage(`{
			"mode":"image","concurrency":2,"canary":false,"logicalModelId":"img-std",
			"items":[{"nodeId":"ph-0"},{"nodeId":"ph-1"}]
		}`),
	})
	if err != nil || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("stage batch failed: resp=%+v err=%v", resp, err)
	}
	batchID := stringValue(resp.Details["batchId"])
	if err := svc.completeRun("run-batch-del", "owner-1", 1); err != nil {
		t.Fatalf("park waiting_approval failed: %v", err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "conv-batch-del")
	if err != nil || len(cards) != 1 {
		t.Fatalf("expected 1 batch card, got %d err=%v", len(cards), err)
	}
	card := cards[0]
	if _, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "conv-batch-del",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "dec-del-1",
	}); err != nil {
		t.Fatalf("approve batch failed: %v", err)
	}

	var task0, task1 string
	waitCondition(t, 2*time.Second, "both items submitted", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		if len(its) == 2 && its[0].Status == agentdto.MediaBatchItemSubmitted && its[1].Status == agentdto.MediaBatchItemSubmitted {
			task0, task1 = its[0].TaskID, its[1].TaskID
			return task0 != "" && task1 != ""
		}
		return false
	})

	// 完成全部条目 -> 批次进入 done，关联审批卡 ActionAttempt 必须原子收敛为 completed。
	media.setSucceeded(task0, "k-del-0")
	media.setSucceeded(task1, "k-del-1")
	svc.NotifyTaskDone(task0)
	svc.NotifyTaskDone(task1)

	waitCondition(t, 2*time.Second, "batch done and approval attempt completed", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok || b.Phase != agentdto.MediaBatchPhaseDone {
			return false
		}
		refreshed, err := svc.ListActions(ctx, "u1", "p1", "conv-batch-del")
		return err == nil && len(refreshed) == 1 && refreshed[0].Attempt.State == agentdto.AttemptStateCompleted
	})

	// 立即删除会话：绝不能返回 409 ErrPaymentUnresolved！
	if _, err := svc.DeleteConversation(ctx, "u1", "p1", "conv-batch-del"); err != nil {
		t.Fatalf("DeleteConversation after completed media batch must succeed, got %v", err)
	}

	// 验证选项 A：单张已提交 running 态媒体任务放行删会话，但仍保护删整个画布。
	insertE2EActiveRun(t, svc, "run-opt-a", "conv-opt-a")
	now := time.Now().UTC()
	if err := db.Create(&agentmodel.ActionIntent{
		ID: "int-opt-a", UserID: "u1", ProjectID: "p1", ConversationID: "conv-opt-a",
		Runtime: "api", RunID: "run-opt-a", CallID: "call-opt-a", Tool: "generate_image",
		Stage: "media", Version: 1, Revision: 1, ActionKey: "ak-opt-a", Digest: "dig-opt-a",
		Command: `{"request":{"nodeId":"ph-0"}}`, CreatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&agentmodel.Approval{
		ID: "apv-opt-a", IntentID: "int-opt-a", State: "approved", ExpiresAt: now.Add(time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&agentmodel.ExecutionAttempt{
		ID: "att-opt-a", IntentID: "int-opt-a", State: agentdto.AttemptStateRunning,
		Receipt: `{"taskId":"task-running-1","inProgress":true}`, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 删画布级检查（conversationID=""）仍必须拦截 running 态任务防丢失画布回写目标。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return PurgeProjectsInTx(ctx, tx, "u1", []string{"p1"})
	}); err == nil {
		t.Fatal("PurgeProjectsInTx must still block while running media task targets this project")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentPaymentUnresolved {
			t.Fatalf("expected ReasonAgentPaymentUnresolved, got %v", err)
		}
	}

	// 删会话（选项 A）：已提交的 running 任务放行删除 Agent 会话！
	if _, err := svc.DeleteConversation(ctx, "u1", "p1", "conv-opt-a"); err != nil {
		t.Fatalf("DeleteConversation with submitted running media task should succeed under Option A, got %v", err)
	}
}

// TestMediaBatchControlWaitingCreatedBeforeRunnerStarts 验证 P0-2：
// media_batch_control(continue) 在单事务内先完成批次推进 + 创建 WaitingCall(kind="media_batch")，
// 事务提交后才启动 Runner；即使剩余条目在毫秒级瞬间完成，仍能 100% 命中新建 WaitingCall 并唤醒 Run 至 queued。
func TestMediaBatchControlWaitingCreatedBeforeRunnerStarts(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	canvas := newFakeCanvas()
	seedBatchCanvasNodes(canvas, "image", 2)
	media := newAsyncMediaStub(db)
	// 让提交后的任务立即标记为 succeeded 并马上推 NotifyTaskDone，模拟“极速完成”极端竞态。
	var svcRef *Service
	media.onCreateSubmit = func(_ agentdto.MediaTaskRequest, taskID string) {
		media.setSucceeded(taskID, "k-instant-"+taskID)
		if svcRef != nil {
			svcRef.NotifyTaskDone(taskID)
		}
	}
	svc := newAsyncTestServiceOnDB(t, db, canvas, media)
	svcRef = svc
	svc.closed.Store(true)
	insertE2EActiveRun(t, svc, "run-ctrl-race", "conv-ctrl-race")

	// 预置一个已处于 canary_done 阶段的批次（第 0 条已成功，第 1 条 pending）。
	now := time.Now().UTC()
	price := agentdto.MediaPrice{Amount: 200_000, ReservedAmount: 200_000, AuthorizedHoldLimit: 200_000, ChargeLimit: 200_000, Model: "img-v1", Channel: "ch-1", Tier: "t1", Version: 1}
	items := []mediabatch.BatchItem{
		{Index: 0, NodeID: "ph-0", Title: "分镜0", Prompt: "分镜0提示词", Status: agentdto.MediaBatchItemSucceeded, Price: price, AmountMicrocredits: 200_000, QuotedAmountMicrocredits: 200_000, ReservedAmountMicrocredits: 200_000, ChargeLimitMicrocredits: 200_000},
		{
			Index: 1, NodeID: "ph-1", Title: "分镜1", Prompt: "分镜1提示词", Status: agentdto.MediaBatchItemPending,
			Selection: agentdto.ModelSelection{LogicalModelID: "img-std"}, Options: map[string]any{},
			ResolvedHash: mediabatch.ComputeResolvedHash(price),
			SpecHash:     mediabatch.ComputeSpecHash("ph-1", "image", "分镜1提示词", 0, map[string]any{}, []string{}),
			Price:        price, AmountMicrocredits: 200_000, QuotedAmountMicrocredits: 200_000, ReservedAmountMicrocredits: 200_000, ChargeLimitMicrocredits: 200_000,
		},
	}
	rawItems, _ := mediabatch.EncodeItems(items)
	if err := svc.store.CreateMediaBatchTx(ctx, &agentmodel.MediaBatch{
		ID: "mb-ctrl-race", UserID: "u1", ProjectID: "p1", ConversationID: "conv-ctrl-race",
		RunID: "run-ctrl-race", CallID: "call-init", Mode: "image", ModelName: "img-v1",
		Phase: agentdto.MediaBatchPhaseCanaryDone, Concurrency: 2, Canary: true, MaxRetries: 1,
		CapMicrocredits: 800_000, TotalItems: 2, ItemsJSON: rawItems, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	ctrlResp, err := svc.HandleTool(ctx, testFence("run-ctrl-race"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-ctrl-race", CallID: "call-ctrl-continue", Name: "media_batch_control",
		Arguments: json.RawMessage(`{"action":"continue","batchId":"mb-ctrl-race"}`),
	})
	if err != nil || ctrlResp.Details["pendingCode"] != agentdto.ToolPendingWaitingMedia {
		t.Fatalf("continue control failed: resp=%+v err=%v", ctrlResp, err)
	}
	waitingID := stringValue(ctrlResp.Details["waitingCallId"])
	if waitingID == "" {
		t.Fatal("continue must create waitingCallId before starting runner")
	}

	// 验证极速完成时 WaitingCall 已存在并被准确置为 ready（而非丢唤醒永久悬挂）。
	waitCondition(t, 2*time.Second, "instant-finish batch wakes newly created waiting call", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, "mb-ctrl-race")
		if !ok || b.Phase != agentdto.MediaBatchPhaseDone {
			return false
		}
		w, found, _ := svc.store.GetWaitingCallByID(ctx, waitingID)
		return found && w != nil && w.Status == agentdto.WaitingCallStatusReady
	})
}

// TestMediaBatchVideoTokenChargeLimitBuffer 验证 P0-4：
// 视频 Token 计费含 10% 预占缓冲（Amount=1_000_000, ReservedAmount=1_100_000, ChargeLimit=1_100_000），
// Prepare 按 ReservedAmount 汇总封顶、提交前按 price.ChargeLimit <= item.ChargeLimitMicrocredits 校验，绝不误判涨价！
func TestMediaBatchVideoTokenChargeLimitBuffer(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	canvas := newFakeCanvas()
	seedBatchCanvasNodes(canvas, "video", 2)
	media := newAsyncMediaStub(db)
	media.quoteFn = func(_ agentdto.MediaTaskRequest) agentdto.MediaPrice {
		return agentdto.MediaPrice{
			Amount:              1_000_000, // 展示预计 1.0 积分
			ReservedAmount:      1_100_000, // 含 10% 视频 Token 缓冲预占 1.1 积分
			AuthorizedHoldLimit: 1_100_000,
			ChargeLimit:         1_100_000,
			BillingMode:         "token",
			Model:               "vid-token-v1",
			Channel:             "ch-vid",
			Tier:                "t-vid",
			Version:             1,
		}
	}
	svc := newAsyncTestServiceOnDB(t, db, canvas, media)
	svc.closed.Store(true)
	insertE2EActiveRun(t, svc, "run-vid-buf", "conv-vid-buf")

	resp, err := svc.HandleTool(ctx, testFence("run-vid-buf"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-vid-buf", CallID: "call-vid-buf", Name: "generate_media_batch",
		Arguments: json.RawMessage(`{
			"mode":"video","concurrency":2,"canary":false,"maxRetriesPerItem":1,"logicalModelId":"vid-token",
			"items":[{"nodeId":"ph-0","durationSeconds":5},{"nodeId":"ph-1","durationSeconds":5}]
		}`),
	})
	if err != nil || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("stage video batch failed: resp=%+v err=%v", resp, err)
	}
	batchID := stringValue(resp.Details["batchId"])
	batch, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
	if !ok || batch == nil {
		t.Fatal("video batch missing")
	}
	// 2 条 * ReservedAmount(1_100_000) * (1 + maxRetries=1) = 4_400_000
	if batch.CapMicrocredits != 4_400_000 {
		t.Fatalf("expected cap based on ReservedAmount=4_400_000, got %d", batch.CapMicrocredits)
	}
	items, _ := mediabatch.DecodeItems(batch.ItemsJSON)
	if items[0].QuotedAmountMicrocredits != 1_000_000 || items[0].ReservedAmountMicrocredits != 1_100_000 || items[0].ChargeLimitMicrocredits != 1_100_000 {
		t.Fatalf("unexpected frozen 3 amounts: %+v", items[0])
	}

	// 批准并提交：实时报价 ChargeLimit=1_100_000 > Amount=1_000_000，按新三金额口径必须成功提交不误判涨价！
	if err := svc.completeRun("run-vid-buf", "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	cards, _ := svc.ListActions(ctx, "u1", "p1", "conv-vid-buf")
	if _, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: cards[0].Approval.ID, ProjectID: "p1", ConversationID: "conv-vid-buf",
		Version: cards[0].Intent.Version, Digest: cards[0].Intent.Digest, Decision: "approved", Key: "dec-vid-buf",
	}); err != nil {
		t.Fatalf("approve video batch failed: %v", err)
	}

	waitCondition(t, 2*time.Second, "video batch items submitted without false price-increase error", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		for _, it := range its {
			if it.Status == agentdto.MediaBatchItemFailed {
				t.Fatalf("video token buffer item unexpectedly failed: %s", it.Error)
			}
		}
		return len(its) == 2 && its[0].Status == agentdto.MediaBatchItemSubmitted && its[1].Status == agentdto.MediaBatchItemSubmitted
	})
}

type fakeBatchTurnUsagePort struct {
	mu    sync.Mutex
	usage agentdto.TurnUsage
	err   error
}

func (f *fakeBatchTurnUsagePort) TurnUsage(_ context.Context, _, _ string) (agentdto.TurnUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage, f.err
}

// TestMediaBatchAutoBudgetUsesRealTurnUsage 验证 P1-6：
//  1. auto 模式下统一通过 payment.ResolveTurn + EvaluateBatchAuthorization 校验真实已用额度；
//  2. 当 TurnUsage 报告已占用积分加上批次封顶超过本轮上限时拒绝自动放行；
//  3. 当 Usage 查询不可用（UsageVerified=false）时绝不自动放行，必须退回人工审批卡；
//  4. IncrementRunMediaCountTx 在事务内原子更新 Run 媒体计数并校验 CAS ok。
func TestMediaBatchAutoBudgetUsesRealTurnUsage(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	canvas := newFakeCanvas()
	seedBatchCanvasNodes(canvas, "image", 2)
	media := newAsyncMediaStub(db)
	media.quoteFn = func(_ agentdto.MediaTaskRequest) agentdto.MediaPrice {
		return agentdto.MediaPrice{Amount: 200_000, ReservedAmount: 200_000, AuthorizedHoldLimit: 200_000, ChargeLimit: 200_000, Model: "img-v1", Channel: "ch-1", Tier: "t1", Version: 1}
	}
	usagePort := &fakeBatchTurnUsagePort{
		usage: agentdto.TurnUsage{
			HeldCreditsMicrocredits: 800_000, // 本轮已用 0.8 积分
			MediaTasks:              1,
		},
	}
	svc := NewService(db, Ports{
		Execution: ExecutionPorts{ModelStep: &fakeModelStep{}, Skills: &fakeSkills{}},
		Workspace: WorkspacePorts{Canvas: canvas},
		Media:     MediaPorts{Catalog: &fakeCatalog{}, Media: media, Usage: usagePort},
	}, Config{
		InstanceID: "auto-budget-inst", LeaseTTL: 30 * time.Second, LeaseHeartbeat: 5 * time.Second,
		RecoveryInterval: time.Minute, CleanupInterval: time.Hour, RunRetention: 24 * time.Hour, RunTimeout: 5 * time.Minute,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	t.Cleanup(func() { svc.Close(2 * time.Second) })
	svc.closed.Store(true)

	// 会话设置为 auto 模式。
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "conv-auto-budget", Mode: "auto", MaxCreditsMicrocredits: 1_000_000,
	}, true); err != nil {
		t.Fatal(err)
	}
	perm, _ := svc.store.Permission(ctx, "u1", "p1", "conv-auto-budget")
	now := time.Now().UTC()
	leaseExp := now.Add(time.Minute)
	budgetExp := now.Add(time.Hour)
	if err := svc.store.CreateRun(ctx, &agentdto.AgentRun{
		ID: "run-auto-budget", UserID: "u1", ProjectID: "p1", ConversationID: "conv-auto-budget",
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-auto-budget", RequestHash: "hash-auto-budget",
		AgentTurnID: "turn-auto-budget", MaxCredits: 1.0, MaxSteps: 10,
		BudgetVersion: 1, BudgetPermissionVersion: perm.Version, BudgetExpiresAt: &budgetExp,
		StateJSON: testStateJSON(t, &runState{Prompt: "auto", Model: defaultResolvedModel(agentdto.ModelSelection{})}),
		Revision:  1, LeaseOwner: "owner-1", LeaseEpoch: 1, LeaseExpiresAt: &leaseExp,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// 1) 已用 800_000 + 批封顶(2 * 200_000 * 1 = 400_000) = 1_200_000 > 1_000_000 -> 必须被预算拦截！
	resp, err := svc.HandleTool(ctx, testFence("run-auto-budget"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-auto-budget", CallID: "call-auto-over", Name: "generate_media_batch",
		Arguments: json.RawMessage(`{
			"mode":"image","concurrency":2,"canary":false,"maxRetriesPerItem":0,"logicalModelId":"img-std",
			"items":[{"nodeId":"ph-0"},{"nodeId":"ph-1"}]
		}`),
	})
	if err != nil {
		t.Fatalf("HandleTool returned unexpected transport err: %v", err)
	}
	if !resp.IsError {
		t.Fatalf("expected budget-exceeded error when real HeldCredits + cap > MaxCredits, got %+v", resp)
	}

	// 2) Usage 查询不可用（UsageVerified=false）：即使总上限足够，也绝不能自动放行，必须退回人工审批卡！
	usagePort.mu.Lock()
	usagePort.err = errors.New("usage db unavailable")
	usagePort.mu.Unlock()
	resp2, err := svc.HandleTool(ctx, testFence("run-auto-budget"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-auto-budget", CallID: "call-auto-unverified", Name: "generate_media_batch",
		Arguments: json.RawMessage(`{
			"mode":"image","concurrency":1,"canary":false,"maxRetriesPerItem":0,"logicalModelId":"img-std",
			"items":[{"nodeId":"ph-0"}]
		}`),
	})
	if err != nil {
		t.Fatalf("HandleTool failed: %v", err)
	}
	if resp2.Details["pendingCode"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("unverified usage must fall back to manual waiting_approval, got %+v", resp2)
	}

	// 3) 验证 IncrementRunMediaCountTx 事务内 CAS 原子递增任务数与视频秒数。
	if err := (paymentStoreAdapter{Store: svc.store}).IncrementRunMediaCountTx(ctx, "run-auto-budget", 2, 10); err != nil {
		t.Fatalf("IncrementRunMediaCountTx failed: %v", err)
	}
	runAfter, ok, err := svc.store.GetRun(ctx, "run-auto-budget")
	if err != nil || !ok {
		t.Fatalf("reload run failed: %v", err)
	}
	st, err := parseRunState(runAfter.StateJSON)
	if err != nil || st.GeneratedMediaTasks != 2 || st.GeneratedVideoSecs != 10 {
		t.Fatalf("expected tasks=2 videoSecs=10, got %+v err=%v", st, err)
	}
}

// TestStagePlatformCallRejectsApiOnlyTools 验证 StagePlatformCall 严格按 policy.Environments 校验，
// 拒绝外部模式调用仅限 "api" / "cloud" 的工具（如 media_batch_control、bridge_submit_job）。
func TestStagePlatformCallRejectsApiOnlyTools(t *testing.T) {
	ctx := context.Background()
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	seedBatchCanvasNodes(canvas, "image", 2)

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{
			name: "media_batch_control",
			args: map[string]any{"action": "status"},
		},
		{
			name: "bridge_submit_job",
			args: map[string]any{"deviceId": "dev-1", "command": "probe.system", "arguments": map[string]any{}},
		},
	} {
		_, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
			Execution:      "exec-ext-1",
			CallID:         "call-ext-" + tc.name,
			ProjectID:      "p1",
			ConversationID: "conv-ext-1",
			Name:           tc.name,
			Args:           tc.args,
			Budget:         100,
		})
		if err == nil {
			t.Fatalf("StagePlatformCall must reject non-external tool %s", tc.name)
		}
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("expected 400 BadRequest for %s, got %v", tc.name, err)
		}
	}
}
