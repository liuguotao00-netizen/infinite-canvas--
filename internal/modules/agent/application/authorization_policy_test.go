package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/modules/agent/application/payment"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

func setMediaPermission(t *testing.T, svc *Service, mode string) {
	t.Helper()
	ctx := t.Context()
	current, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	current.Mode = mode
	if _, err := svc.SessionAccess(ctx, "u1", current, true); err != nil {
		t.Fatal(err)
	}
}

func setMediaPermissionBudget(t *testing.T, svc *Service, mode string, maxCreditsMicrocredits int64) {
	t.Helper()
	setMediaPermissionLimits(t, svc, mode, maxCreditsMicrocredits, 0, 0)
}

func setMediaPermissionLimits(t *testing.T, svc *Service, mode string, maxCreditsMicrocredits int64, maxGenerationTasks, maxVideoSeconds int) {
	t.Helper()
	ctx := t.Context()
	current, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	current.Mode = mode
	current.MaxCreditsMicrocredits = maxCreditsMicrocredits
	current.MaxGenerationTasks = maxGenerationTasks
	current.MaxVideoSeconds = maxVideoSeconds
	if _, err := svc.SessionAccess(ctx, "u1", current, true); err != nil {
		t.Fatal(err)
	}
}

func handleMediaTool(t *testing.T, svc *Service, callID string, args map[string]any) agentdto.BridgeToolResponse {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: callID, Name: "generate_image", Arguments: raw,
	})
	if err != nil {
		t.Fatalf("handle tool %s: %v", callID, err)
	}
	return resp
}

func findActionCard(t *testing.T, svc *Service, callID string) agentdto.ActionCard {
	t.Helper()
	rows, err := svc.ListActions(t.Context(), "u1", "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range rows {
		if card.Intent.CallID == callID {
			return card
		}
	}
	t.Fatalf("未找到调用 %s 的动作记录", callID)
	return agentdto.ActionCard{}
}

func TestMediaAuthorizationThreeModesZeroBudgetAndSource(t *testing.T) {
	t.Run("read_only blocks paid media", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		setMediaPermission(t, svc, "read_only")
		resp := handleMediaTool(t, svc, "readonly-media", map[string]any{"prompt": "只读", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "read_only" || len(media.requests) != 0 {
			t.Fatalf("只读模式不得产生媒体授权或任务: %+v requests=%d", resp.Details, len(media.requests))
		}
		rows, _ := svc.store.ActionCards(t.Context(), "u1", "p1", "c1", "")
		if len(rows) != 0 {
			t.Fatalf("只读模式不得登记审批: %+v", rows)
		}
	})

	t.Run("request_approval records manual source and ignores key prefix", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "approval-media", map[string]any{"prompt": "审批", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" || len(media.requests) != 0 {
			t.Fatalf("审批模式必须先等待确认: %+v requests=%d", resp.Details, len(media.requests))
		}
		card := findActionCard(t, svc, "approval-media")
		if card.Approval.State != "pending" || card.Approval.Source != "" {
			t.Fatalf("待审批卡不应伪造来源: %+v", card.Approval)
		}
		// 客户端使用 auto- 前缀的幂等键也不能把人工决定伪造成自动授权。
		done, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "auto-spoof-" + card.Approval.ID, Decision: "approved",
		})
		if err != nil || done.Approval.Source != "manual" || done.Attempt.State != "completed" || len(media.requests) != 1 {
			t.Fatalf("人工批准来源或执行异常: %+v requests=%d err=%v", done, len(media.requests), err)
		}
	})

	t.Run("auto within positive budget executes and records auto source", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		resp := handleMediaTool(t, svc, "auto-media", map[string]any{"prompt": "自动", "sourceNodeIds": []any{}})
		if resp.IsError || len(media.requests) != 1 {
			t.Fatalf("正预算自动模式应执行一笔: %+v requests=%d", resp.Details, len(media.requests))
		}
		card := findActionCard(t, svc, "auto-media")
		if card.Approval.State != "approved" || card.Approval.Source != "auto" || card.Attempt.State != "completed" {
			t.Fatalf("自动授权来源/状态错误: %+v", card)
		}
	})

	t.Run("non-positive maxCredits is rejected instead of magical fallback to approval", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 0 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		resp := handleMediaTool(t, svc, "zero-budget-media", map[string]any{"prompt": "零预算", "sourceNodeIds": []any{}})
		if !resp.IsError || len(media.requests) != 0 {
			t.Fatalf("非正数积分上限必须显式拒绝而非退回审批: %+v requests=%d", resp.Details, len(media.requests))
		}
		rows, _ := svc.store.ActionCards(t.Context(), "u1", "p1", "c1", "")
		if len(rows) != 0 {
			t.Fatalf("非正数积分上限被拒绝时不得创建审批卡: %+v", rows)
		}
	})

	t.Run("unverified usage or insufficient remaining budget never auto pays", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		usage.err = errors.New("usage unavailable")
		resp := handleMediaTool(t, svc, "usage-error", map[string]any{"prompt": "额度未知", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" || len(media.requests) != 0 {
			t.Fatalf("无法核实额度不得自动付费: %+v requests=%d", resp.Details, len(media.requests))
		}
		// 换会话权限版本失效未决卡后，构造剩余额度不足场景。
		usage.err = nil
		usage.set(agentdto.TurnUsage{HeldCreditsMicrocredits: 200_000_000 - 100_000})
		setMediaPermission(t, svc, "auto")
		resp = handleMediaTool(t, svc, "budget-low", map[string]any{"prompt": "额度不足", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" || len(media.requests) != 0 {
			t.Fatalf("剩余额度不足必须回到审批: %+v requests=%d", resp.Details, len(media.requests))
		}
	})

	t.Run("hard task and video second limits reject before card", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.MaxGenerationTasks = 1
			run.MaxVideoSeconds = 5
		})
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")
		usage.set(agentdto.TurnUsage{MediaTasks: 1})
		resp := handleMediaTool(t, svc, "task-limit", map[string]any{"prompt": "超额", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "generation_budget_exceeded" || len(media.requests) != 0 {
			t.Fatalf("任务数上限必须直接拒绝: %+v requests=%d", resp.Details, len(media.requests))
		}
		usage.set(agentdto.TurnUsage{MediaTasks: 0, VideoSeconds: 0})
		raw, _ := json.Marshal(map[string]any{"prompt": "长视频", "sourceNodeIds": []any{}, "seconds": 6})
		videoResp, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "video-limit", Name: "generate_video", Arguments: raw,
		})
		if err != nil || videoResp.Details["code"] != "video_seconds_budget_exceeded" || len(media.requests) != 0 {
			t.Fatalf("视频秒数上限必须直接拒绝: %+v requests=%d err=%v", videoResp.Details, len(media.requests), err)
		}
		rows, _ := svc.store.ActionCards(t.Context(), "u1", "p1", "c1", "")
		if len(rows) != 0 {
			t.Fatalf("硬上限拒绝不得产生审批卡: %+v", rows)
		}
	})

	t.Run("external proposal budget can only tighten", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		media.quoteAmount = 120_000
		_, svc := newTestService(t, ports)
		setMediaPermissionBudget(t, svc, "auto", 100_000_000)
		first, err := svc.StagePlatformCall(t.Context(), "u1", agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: "exec-ceiling", CallID: "ceil-1",
			Name: "generate_image", Args: map[string]any{"prompt": "低预算", "sourceNodeIds": []any{}}, Budget: 0.05,
		})
		if err != nil || first.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("低于报价预算应回到审批: %+v requests=%d err=%v", first, len(media.requests), err)
		}
		var firstCmd payment.Command
		if err := json.Unmarshal([]byte(first.Intent.Command), &firstCmd); err != nil {
			t.Fatal(err)
		}
		if firstCmd.Budget != 0.05 || firstCmd.Authorization.MaxCreditsMicrocredits != 50_000 {
			t.Fatalf("首次外部预算未按请求收紧: %+v", firstCmd.Authorization)
		}
		setMediaPermission(t, svc, "auto") // 使旧卡片失效，避免 approval_deferred。
		second, err := svc.StagePlatformCall(t.Context(), "u1", agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: "exec-ceiling", CallID: "ceil-2",
			Name: "generate_image", Args: map[string]any{"prompt": "放大预算", "sourceNodeIds": []any{}}, Budget: 1000,
		})
		if err != nil || second.Approval.State != "pending" || len(media.requests) != 0 {
			t.Fatalf("外部提高预算不得突破已登记上限: %+v requests=%d err=%v", second, len(media.requests), err)
		}
		var secondCmd payment.Command
		if err := json.Unmarshal([]byte(second.Intent.Command), &secondCmd); err != nil {
			t.Fatal(err)
		}
		if secondCmd.Budget != 0.05 || secondCmd.Authorization.MaxCreditsMicrocredits != 50_000 {
			t.Fatalf("外部参数只能收紧服务端轮次上限: %+v", secondCmd.Authorization)
		}
	})
}

func TestMediaVideoSecondsAccumulateAndRejectCumulativeOverflow(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.MaxCredits = 200
		run.MaxVideoSeconds = 10
		run.MaxGenerationTasks = 2
	})
	setMediaPermission(t, svc, "auto")
	raw, _ := json.Marshal(map[string]any{"prompt": "六秒视频", "sourceNodeIds": []any{}, "seconds": 6})
	first, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "video-1", Name: "generate_video", Arguments: raw,
	})
	if err != nil || first.IsError || len(media.requests) != 1 {
		t.Fatalf("首笔视频自动生成失败: %+v requests=%d err=%v", first.Details, len(media.requests), err)
	}
	if media.requests[0].VideoSeconds != 6 {
		t.Fatalf("冻结请求缺少规范视频秒数: %+v", media.requests[0])
	}
	run, found, err := svc.store.GetRun(t.Context(), testRunID)
	if err != nil || !found {
		t.Fatalf("load run: %v", err)
	}
	state, _ := parseRunState(run.StateJSON)
	if state.GeneratedMediaTasks != 1 || state.GeneratedVideoSecs != 6 {
		t.Fatalf("视频任务计数/秒数未累计: tasks=%d seconds=%d", state.GeneratedMediaTasks, state.GeneratedVideoSecs)
	}
	secondRaw, _ := json.Marshal(map[string]any{"prompt": "五秒视频", "sourceNodeIds": []any{}, "seconds": 5})
	second, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "video-2", Name: "generate_video", Arguments: secondRaw,
	})
	if err != nil || second.Details["code"] != "video_seconds_budget_exceeded" || len(media.requests) != 1 {
		t.Fatalf("累计视频秒数超限必须拒绝: %+v requests=%d err=%v", second.Details, len(media.requests), err)
	}
}

func TestAnalyzeVideoCarriesTrustedTurnBudget(t *testing.T) {
	ports, modelStep, catalog, _, media, _ := newTestPorts()
	catalog.resolve = func(selection agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
		info := defaultResolvedModel(selection)
		info.SupportsImages = true
		info.MaxImages = 4
		return info, nil
	}
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: `{"text":"按时间观察到的画面"}`, TaskID: "task-vision-1"}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.MaxCredits = 150
		state, _ := parseRunState(run.StateJSON)
		state.EnableVideoAnalysis = true
		run.StateJSON = encodeRunState(state)
	})
	resp, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "analyze-1", Name: "analyze_video",
		Arguments: json.RawMessage(`{"nodeId":"v1","question":"画面里有什么？"}`),
	})
	if err != nil || resp.IsError {
		t.Fatalf("解析视频失败: %+v err=%v", resp.Details, err)
	}
	calls := modelStep.snapshot()
	if len(calls) != 2 {
		t.Fatalf("视觉模型批次数错误: %d", len(calls))
	}
	for _, req := range calls {
		if req.AgentTurnID != "turn-1" || req.MaxCredits != 150 || !req.Model.SupportsImages {
			t.Fatalf("视频分析模型步未携带可信轮次预算或视觉能力: %+v", req)
		}
		if req.RunID != testRunID || req.IdempotencyKey == "" || req.ClientTaskID == "" {
			t.Fatalf("视频分析模型步缺少稳定批次身份: %+v", req)
		}
	}
	if len(media.requests) != 0 {
		t.Fatalf("视频分析不得创建生成任务或累计生成秒数: %+v", media.requests)
	}
	run, _, _ := svc.store.GetRun(t.Context(), testRunID)
	state, _ := parseRunState(run.StateJSON)
	if state.GeneratedMediaTasks != 0 || state.GeneratedVideoSecs != 0 {
		t.Fatalf("分析不应累计生成计数: tasks=%d seconds=%d", state.GeneratedMediaTasks, state.GeneratedVideoSecs)
	}
}

func TestMediaAuthorizationRechecksQuoteBudgetAndPermission(t *testing.T) {
	t.Run("no quote never stages or executes", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		media.quoteErr = errors.New("quote unavailable")
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		resp := handleMediaTool(t, svc, "no-quote", map[string]any{"prompt": "无报价", "sourceNodeIds": []any{}})
		if !resp.IsError || len(media.requests) != 0 {
			t.Fatalf("无报价不得生成审批卡或任务: %+v requests=%d", resp.Details, len(media.requests))
		}
		rows, _ := svc.store.ActionCards(t.Context(), "u1", "p1", "c1", "")
		if len(rows) != 0 {
			t.Fatalf("无报价不得留下审批记录: %+v", rows)
		}
	})

	t.Run("price increased before manual approval invalidates", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "price-change", map[string]any{"prompt": "涨价", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval failed: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "price-change")
		media.mu.Lock()
		media.quoteAmount = 240_000
		media.mu.Unlock()
		done, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-after-price", Decision: "approved",
		})
		if err != nil || done.Approval.State != "invalidated" || len(media.requests) != 0 {
			t.Fatalf("涨价后旧报价授权必须失效且不执行: %+v requests=%d err=%v", done, len(media.requests), err)
		}
	})

	t.Run("manual approval cannot exceed positive credit cap", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		usage := &fakeTurnUsage{}
		ports.Media.Usage = usage
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.MaxCredits = 1 })
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")
		resp := handleMediaTool(t, svc, "manual-cap", map[string]any{"prompt": "超上限", "sourceNodeIds": []any{}})
		if resp.Details["code"] != "waiting_approval" {
			t.Fatalf("stage approval failed: %+v", resp.Details)
		}
		card := findActionCard(t, svc, "manual-cap")
		usage.set(agentdto.TurnUsage{HeldCreditsMicrocredits: 1_000_000})
		_, err := svc.DecideAction(t.Context(), "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID,
			Version: card.Intent.Version, Digest: card.Intent.Digest, Key: "approve-over-cap", Decision: "approved",
		})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
			t.Fatalf("人工批准突破正数积分上限必须明确拒绝: %v", err)
		}
		if len(media.requests) != 0 {
			t.Fatalf("超上限人工批准不得执行任务: %d", len(media.requests))
		}
		stillPending := findActionCard(t, svc, "manual-cap")
		if stillPending.Approval.State != "invalidated" || stillPending.Attempt.State != "closed" {
			t.Fatalf("预算拒绝应把待审批卡收敛为失效并关闭尝试，避免无限等待: %+v", stillPending.Approval)
		}
	})
}
