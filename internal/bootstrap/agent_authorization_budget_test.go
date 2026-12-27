package bootstrap

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	"mfncanvas/internal/platform/kernel"
)

func TestC2ConcurrentBudgetLastTenCreditsOnlyOneSucceeds(t *testing.T) {
	const tenCredits = int64(10_000_000)
	f := newBillingChainFixtureWithAmount(t, tenCredits)
	// 外部首笔正预算必须先由用户通过权限服务显式确认，外部自报额度才能被封顶为可信轮次预算。
	ctx := canvasTestContext(f.userID)
	permission, err := f.agent.SessionAccess(ctx, f.userID, agentdto.SessionPermission{ProjectID: f.canvasID, ConversationID: "conv-billing"}, false)
	if err != nil {
		t.Fatalf("read session permission: %v", err)
	}
	permission.Mode = "request_approval"
	permission.MaxCreditsMicrocredits = 100_000_000
	if _, err := f.agent.SessionAccess(ctx, f.userID, permission, true); err != nil {
		t.Fatalf("confirm session budget: %v", err)
	}
	first := stageApprovedMediaPaymentWith(t, f, "call-budget-a", "预算第一张", 100)
	second := stageApprovedMediaPaymentWith(t, f, "call-budget-b", "预算第二张", 100)
	if first.request.AgentTurnID == "" || first.request.AgentTurnID != second.request.AgentTurnID {
		t.Fatalf("同一执行应共享可信轮次: %q / %q", first.request.AgentTurnID, second.request.AgentTurnID)
	}
	if first.request.MaxCredits != 100 || second.request.MaxCredits != 100 {
		t.Fatalf("轮次预算未冻结: %v / %v", first.request.MaxCredits, second.request.MaxCredits)
	}
	// 已占用 90 积分，轮次上限 100，每笔实际预占 10：仅允许再成功一笔。
	prior := &billingmodel.BillingOrder{
		ID: "bo-prior-c2", UserID: f.userID, IdempotencyKey: "prior-c2", RequestHash: "prior-c2",
		Status: billingdto.BillingStatusReserved, ReservedAmountMicrocredits: 90_000_000,
		AgentTurnID: first.request.AgentTurnID, ModelKey: f.modelKey, Capability: "image", Pool: "image",
		CreatedAt: time.Now().UTC().Format(time.RFC3339), UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := f.store.Create(prior).Error; err != nil {
		t.Fatalf("seed prior turn usage: %v", err)
	}
	var wg sync.WaitGroup
	var successes, broadcasts atomic.Int32
	errs := make([]error, 2)
	for index, staged := range []stagedPayment{first, second} {
		wg.Add(1)
		go func(slot int, item stagedPayment) {
			defer wg.Done()
			if _, err := f.createQuotedTask(item, f.consumeCard(item), func() { broadcasts.Add(1) }); err != nil {
				errs[slot] = err
			} else {
				successes.Add(1)
			}
		}(index, staged)
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("并发最后一笔额度应仅一笔成功: successes=%d errs=%v", successes.Load(), errs)
	}
	if broadcasts.Load() != 1 {
		t.Fatalf("成功广播应恰好一次: %d", broadcasts.Load())
	}
	var budgetRejected bool
	for _, err := range errs {
		if err == nil {
			continue
		}
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Reason == kernel.ReasonAgentBudgetExceeded {
			budgetRejected = true
		}
	}
	if !budgetRejected {
		t.Fatalf("失败方必须明确返回额度不足: %v", errs)
	}
	var tasks, newOrders, ledger int64
	_ = f.store.Model(&generationmodel.Task{}).Where("user_id=?", f.userID).Count(&tasks).Error
	_ = f.store.Model(&billingmodel.BillingOrder{}).Where("user_id=? AND id<>?", f.userID, prior.ID).Count(&newOrders).Error
	_ = f.store.Model(&billingmodel.CreditLedgerEntry{}).Where("user_id=? AND type=?", f.userID, billingdto.CreditLedgerReserve).Count(&ledger).Error
	if tasks != 1 || newOrders != 1 || ledger != 1 {
		t.Fatalf("并发预占残留 tasks=%d orders=%d ledger=%d", tasks, newOrders, ledger)
	}
	// 落败授权未消费，保持 ready 且没有第二次建单。
	var attempts []agentmodel.ExecutionAttempt
	if err := f.store.Where("intent_id IN ?", []string{first.card.Intent.ID, second.card.Intent.ID}).Find(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	claimed, ready := 0, 0
	for _, attempt := range attempts {
		switch attempt.State {
		case "claimed":
			claimed++
		case "ready":
			ready++
		}
	}
	if claimed != 1 || ready != 1 {
		t.Fatalf("并发授权状态异常: claimed=%d ready=%d attempts=%+v", claimed, ready, attempts)
	}
}

// TestVideoAnalysisBatchModelStepsStableIdentityReplayForBilling 验证视频分析批次走同步直连 LLM Gateway：
// 每批直接关联同一 AgentTurnID/MaxCreditsMicrocredits 与 scene="agent_direct_text" 账单（绝不落 tasks/task_text_delta），
// 同批次幂等键重放防二次扣费，超过轮次上限拒绝且不残留账单。
func TestVideoAnalysisBatchModelStepsStableIdentityReplayForBilling(t *testing.T) {
	f := newLogicalPricingFixture(t)
	model := f.createLogicalModel(t, "lp-video-batch", "unified", 10_000_000, 100, 50)
	runBatch := func(batch, turnID string, maxCreditsMicro int64) (*generationdto.DirectTextStepResult, error) {
		idem := "video-analysis:" + batch
		return f.env.generation.ExecuteDirectTextStep(context.Background(), f.user, generationdto.DirectTextStepRequest{
			LogicalModelID:         model.ID,
			Operation:              "video_analysis",
			ProjectID:              "proj-video",
			ClientTaskID:           "va-" + batch,
			IdempotencyKey:         idem,
			AgentTurnID:            turnID,
			MaxCreditsMicrocredits: maxCreditsMicro,
			Input: map[string]any{
				"mode": "text", "operation": "video_analysis", "prompt": "video batch", "config": map[string]any{},
				"messages": []any{map[string]any{"role": "user", "content": "video batch"}},
				"metadata": map[string]any{"source": "video_analysis", "videoAnalysis": true, "videoAnalysisBatch": batch},
			},
		}, nil)
	}
	first, err := runBatch("batch-0", "turn-video-analysis", 20_000_000)
	if err != nil || first == nil || first.ErrorCode != "" || first.BillingOrderID == "" {
		t.Fatalf("first video analysis batch: res=%+v err=%v", first, err)
	}
	// 在轮次预算尚未占满时重放 batch-0 同幂等键，必须触发幂等冲突拒绝，绝不二次发起付费调用。
	if _, err := runBatch("batch-0", "turn-video-analysis", 20_000_000); err == nil {
		t.Fatal("已结账单的同幂等键重放必须拒绝防重")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonConflict {
			t.Fatalf("幂等重放拒绝原因异常: %v", err)
		}
	}
	second, err := runBatch("batch-1", "turn-video-analysis", 20_000_000)
	if err != nil || second == nil || second.ErrorCode != "" || second.BillingOrderID == "" {
		t.Fatalf("second video analysis batch: res=%+v err=%v", second, err)
	}
	if first.BillingOrderID == second.BillingOrderID {
		t.Fatalf("不同批次应创建独立直连账单: %q / %q", first.BillingOrderID, second.BillingOrderID)
	}
	for _, orderID := range []string{first.BillingOrderID, second.BillingOrderID} {
		var order billingmodel.BillingOrder
		if err := f.env.store.Where("id = ?", orderID).First(&order).Error; err != nil {
			t.Fatalf("load direct order %s: %v", orderID, err)
		}
		if order.TaskID != "" || order.Scene != billingdto.SceneAgentDirectText || order.AgentTurnID != "turn-video-analysis" || order.Status != billingdto.BillingStatusSettled {
			t.Fatalf("视频分析直连账单字段异常: %+v", order)
		}
	}
	// 强断言：同步直连思考步绝不写 tasks / task_text_delta 表。
	var taskCount, deltaCount int64
	_ = f.env.store.Model(&generationmodel.Task{}).Where("user_id = ?", f.userID).Count(&taskCount).Error
	_ = f.env.store.Model(&generationmodel.TaskTextDelta{}).Count(&deltaCount).Error
	if taskCount != 0 || deltaCount != 0 {
		t.Fatalf("同步直连视频分析步不得写 tasks/deltas: tasks=%d deltas=%d", taskCount, deltaCount)
	}
	var orders int64
	if err := f.env.store.Model(&billingmodel.BillingOrder{}).Where("user_id = ? AND agent_turn_id = ?", f.userID, "turn-video-analysis").Count(&orders).Error; err != nil {
		t.Fatal(err)
	}
	if orders != 2 {
		t.Fatalf("批次重放不得重复建账单: orders=%d", orders)
	}
	// 第三批超过轮次积分上限必须拒绝，不产生新账单。
	if _, err := runBatch("batch-2", "turn-video-analysis", 20_000_000); err == nil {
		t.Fatal("超过轮次积分上限的分析批次必须拒绝")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
			t.Fatalf("预算超限原因错误: %v", err)
		}
	}
	var afterOrders int64
	_ = f.env.store.Model(&billingmodel.BillingOrder{}).Where("user_id = ? AND agent_turn_id = ?", f.userID, "turn-video-analysis").Count(&afterOrders).Error
	if afterOrders != 2 {
		t.Fatalf("预算拒绝后残留账单: orders=%d", afterOrders)
	}
}

func TestCloudAgentTextStepCountsTowardTurnCreditLimit(t *testing.T) {
	f := newLogicalPricingFixture(t)
	model := f.createLogicalModel(t, "lp-turn-text", "unified", 10_000_000, 100, 50)
	runStep := func(idem, turnID string, maxCreditsMicro int64) (*generationdto.DirectTextStepResult, error) {
		return f.env.generation.ExecuteDirectTextStep(context.Background(), f.user, generationdto.DirectTextStepRequest{
			LogicalModelID:         model.ID,
			Operation:              "agent_text",
			ProjectID:              "proj",
			ClientTaskID:           "client-" + idem,
			IdempotencyKey:         idem,
			AgentTurnID:            turnID,
			MaxCreditsMicrocredits: maxCreditsMicro,
			Input: map[string]any{
				"mode": "text", "operation": "agent_text", "prompt": "step", "config": map[string]any{},
				"messages": []any{map[string]any{"role": "user", "content": "step"}},
			},
		}, nil)
	}
	first, err := runStep("text-step-1", "turn-text-budget", 20_000_000)
	if err != nil || first == nil || first.ErrorCode != "" || first.BillingOrderID == "" {
		t.Fatalf("first direct text step: res=%+v err=%v", first, err)
	}
	var firstOrder billingmodel.BillingOrder
	if err := f.env.store.Where("id = ?", first.BillingOrderID).First(&firstOrder).Error; err != nil {
		t.Fatal(err)
	}
	if firstOrder.AgentTurnID != "turn-text-budget" || firstOrder.Scene != billingdto.SceneAgentDirectText || firstOrder.TaskID != "" {
		t.Fatalf("直连模型步账单属性异常: %+v", firstOrder)
	}
	if firstOrder.ReservedAmountMicrocredits != 10_000_000 || firstOrder.ActualAmountMicrocredits != 10_000_000 {
		t.Fatalf("模型步预占/实结金额异常: %+v", firstOrder)
	}
	if second, err := runStep("text-step-2", "turn-text-budget", 20_000_000); err != nil || second == nil || second.ErrorCode != "" {
		t.Fatalf("second direct text step within budget: res=%+v err=%v", second, err)
	}
	_, err = runStep("text-step-3", "turn-text-budget", 20_000_000)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("模型步超过轮次积分上限必须拒绝: %v", err)
	}
	// maxCreditsMicrocredits=0：账单仍记录同一 AgentTurnID，不受正数轮次上限限制。
	zero, err := runStep("zero-budget-step", "turn-zero-budget", 0)
	if err != nil || zero == nil || zero.ErrorCode != "" || zero.BillingOrderID == "" {
		t.Fatalf("zero budget manual step: res=%+v err=%v", zero, err)
	}
	var zeroOrder billingmodel.BillingOrder
	if err := f.env.store.Where("id = ?", zero.BillingOrderID).First(&zeroOrder).Error; err != nil {
		t.Fatal(err)
	}
	if zeroOrder.AgentTurnID != "turn-zero-budget" || zeroOrder.ReservedAmountMicrocredits != 10_000_000 {
		t.Fatalf("零预算订单轮次不一致: order=%+v", zeroOrder)
	}
	// 全程绝不产生异步 tasks 表记录。
	var taskCount int64
	_ = f.env.store.Model(&generationmodel.Task{}).Where("user_id = ?", f.userID).Count(&taskCount).Error
	if taskCount != 0 {
		t.Fatalf("同步直连模型步不得创建 tasks 行: count=%d", taskCount)
	}
}
