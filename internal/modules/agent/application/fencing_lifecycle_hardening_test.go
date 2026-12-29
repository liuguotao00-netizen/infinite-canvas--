package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/modules/agent/application/payment"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	"mfncanvas/internal/platform/observability"
)

// TestFencingPresentChoicesAndAttachAPIWaitingRejectsStaleOrExpiredLease 验证：
//  1. HandleTool("present_choices") 透传不可变 RunLeaseFence，旧 owner/epoch 与过期租约均返回 ErrStaleLease 且零副作用；
//  2. attachAPIWaitingToRunTx 锁行后强校验 LeaseOwner/LeaseEpoch/LeaseExpiresAt，不以 DB 新 epoch 越权落库；
//  3. preparePayment → resolveMediaTurn 透传不可变 fence，绝不从 DB 重读 run.LeaseOwner/LeaseEpoch 绕过围栏。
func TestFencingPresentChoicesAndAttachAPIWaitingRejectsStaleOrExpiredLease(t *testing.T) {
	ctx := context.Background()

	t.Run("HandleTool present_choices rejects stale and expired fence with zero side effects", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		future := time.Now().UTC().Add(time.Minute)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.LeaseOwner = "owner-2"
			run.LeaseEpoch = 2
			run.LeaseExpiresAt = &future
		})

		args := json.RawMessage(`{"fields":[{"id":"style","label":"风格","type":"single_select","required":true,"options":[{"value":"cinematic","label":"电影感"}]}]}`)
		staleFence := agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-1", LeaseEpoch: 1}
		if _, err := svc.HandleTool(ctx, staleFence, agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "pc-stale-1", Name: "present_choices", Arguments: args,
		}); !errors.Is(err, ErrStaleLease) {
			t.Fatalf("present_choices 旧 fence 应返回 ErrStaleLease，实际: %v", err)
		}

		// 租约到期后，即便 owner/epoch 一致也必须被拒写。
		expired := time.Now().UTC().Add(-2 * time.Second)
		if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Update("lease_expires_at", &expired).Error; err != nil {
			t.Fatal(err)
		}
		expiredFence := agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-2", LeaseEpoch: 2}
		if _, err := svc.HandleTool(ctx, expiredFence, agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "pc-expired-1", Name: "present_choices", Arguments: args,
		}); !errors.Is(err, ErrStaleLease) {
			t.Fatalf("present_choices 过期租约应返回 ErrStaleLease，实际: %v", err)
		}

		// 校验零副作用：无等待行、无等待指针、无表单写入。
		waitings, err := svc.store.ListWaitingCallsForRun(ctx, testRunID)
		if err != nil || len(waitings) != 0 {
			t.Fatalf("失租 present_choices 不得创建 waiting_call: %+v err=%v", waitings, err)
		}
		run, _, err := svc.store.GetRun(ctx, testRunID)
		if err != nil || run.WaitingCallID != "" {
			t.Fatalf("失租 present_choices 不得写入 waiting_call_id: %+v err=%v", run, err)
		}
		work, err := svc.store.ReadWork(ctx, "u1", "p1", "c1")
		if err != nil || work.Form != nil {
			t.Fatalf("失租 present_choices 不得落库表单: %+v err=%v", work.Form, err)
		}
	})

	t.Run("attachAPIWaitingToRunTx enforces fence and writes fence.LeaseEpoch inside tx", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		future := time.Now().UTC().Add(time.Minute)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.LeaseOwner = "owner-2"
			run.LeaseEpoch = 2
			run.LeaseExpiresAt = &future
		})
		now := time.Now().UTC()
		if _, err := svc.store.CreateToolCall(ctx, &agentdto.AgentToolCall{
			ID: "tc-attach-1", RunID: testRunID, CallID: "call-attach-1", ToolName: "present_choices",
			ArgumentsJSON: "{}", Status: agentdto.ToolStatusRunning, LeaseEpoch: 2, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		waiting := &agentmodel.WaitingCall{
			ID: "wc-attach-1", UserID: "u1", ProjectID: "p1", ConversationID: "c1",
			Runtime: "api", RunID: testRunID, CallID: "call-attach-1", ToolName: "present_choices",
			FormID: "f-1", FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting,
			ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		}

		// 1) 旧 fence（owner-1, epoch=1）在事务锁行后必须被拦截，绝不能读取 DB 新 epoch=2 绕过围栏。
		staleErr := svc.store.Transaction(ctx, func(tx *repository.Store) error {
			if err := tx.CreateWaitingCall(ctx, waiting); err != nil {
				return err
			}
			_, err := svc.attachAPIWaitingToRunTx(ctx, tx,
				agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-1", LeaseEpoch: 1},
				waiting, waiting.CallID, "present_choices", agentdto.ToolPendingWaitingInput, nil, now)
			return err
		})
		if !errors.Is(staleErr, ErrStaleLease) {
			t.Fatalf("attachAPIWaitingToRunTx 旧 fence 应返回 ErrStaleLease，实际: %v", staleErr)
		}
		if waitings, _ := svc.store.ListWaitingCallsForRun(ctx, testRunID); len(waitings) != 0 {
			t.Fatalf("事务回滚后不应残留 waiting_call: %+v", waitings)
		}

		// 2) 租约已过期时即使 owner/epoch 一致也必须被拦截。
		expired := now.Add(-time.Second)
		if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
			Update("lease_expires_at", &expired).Error; err != nil {
			t.Fatal(err)
		}
		expiredErr := svc.store.Transaction(ctx, func(tx *repository.Store) error {
			_, err := svc.attachAPIWaitingToRunTx(ctx, tx,
				agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-2", LeaseEpoch: 2},
				waiting, waiting.CallID, "present_choices", agentdto.ToolPendingWaitingInput, nil, now)
			return err
		})
		if !errors.Is(expiredErr, ErrStaleLease) {
			t.Fatalf("attachAPIWaitingToRunTx 过期租约应返回 ErrStaleLease，实际: %v", expiredErr)
		}
	})

	t.Run("preparePayment resolves media turn strictly from passed fence", func(t *testing.T) {
		ports, _, _, canvas, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		future := time.Now().UTC().Add(time.Minute)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.LeaseOwner = "owner-2"
			run.LeaseEpoch = 2
			run.LeaseExpiresAt = &future
			run.MaxCredits = 50
		})
		addImageNode(canvas)
		setMediaPermission(t, svc, "auto")

		intent := agentdto.ActionIntent{
			RunID: testRunID, CallID: "media-fence-1", Runtime: "api",
			ProjectID: "p1", ConversationID: "c1", UserID: "u1",
			Tool: "generate_image", PolicyRevision: 1, Revision: canvas.project.Revision,
		}
		proposal := payment.MediaProposal{
			Args: map[string]any{"nodeId": "img1", "prompt": "测试", "sourceNodeIds": []string{}},
		}

		// 旧 fence 必须直接返回 ErrStaleLease，绝不从 DB 重读 owner-2/epoch=2 放行。
		stale := agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-1", LeaseEpoch: 1}
		if _, _, err := svc.paymentSvc.Prepare(ctx, intent, proposal, &stale); !errors.Is(err, ErrStaleLease) {
			t.Fatalf("preparePayment 旧 fence 应返回 ErrStaleLease，实际: %v", err)
		}

		// nil fence（用于 ReviseAction 等无活跃会话人工修订）不得写入 DB 租约也不得授权自动付费。
		card, decision, err := svc.paymentSvc.Prepare(ctx, intent, proposal, nil)
		if err != nil {
			t.Fatalf("preparePayment(nil fence) 失败: %v", err)
		}
		if decision.AutoExecute {
			t.Fatalf("nil fence 不应获得自动执行授权: %+v", decision)
		}
		cmd := decodePaymentCommand(t, card)
		if cmd.Authorization.LeaseOwner != "" || cmd.Authorization.LeaseEpoch != 0 {
			t.Fatalf("nil fence 不得从 DB 重读租约信息: %+v", cmd.Authorization)
		}

		// 合法 fence 透传后写入的是 fence.LeaseOwner/fence.LeaseEpoch。
		valid := agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-2", LeaseEpoch: 2}
		card2, _, err := svc.paymentSvc.Prepare(ctx, intent, proposal, &valid)
		if err != nil {
			t.Fatalf("preparePayment(valid fence) 失败: %v", err)
		}
		cmd2 := decodePaymentCommand(t, card2)
		if cmd2.Authorization.LeaseOwner != "owner-2" || cmd2.Authorization.LeaseEpoch != 2 {
			t.Fatalf("valid fence 应精确透传至 Authorization: %+v", cmd2.Authorization)
		}
	})
}

// TestWithFencedRunTxRejectsExpiredLeaseWhileSystemCancelAllows 验证 withFencedRunTxStore 对 LeaseExpiresAt 的强校验。
func TestWithFencedRunTxRejectsExpiredLeaseWhileSystemCancelAllows(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()

	expired := time.Now().UTC().Add(-time.Second)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.LeaseOwner = "owner-1"
		run.LeaseEpoch = 1
		run.LeaseExpiresAt = &expired
	})
	before, _, err := svc.store.GetRun(ctx, testRunID)
	if err != nil {
		t.Fatal(err)
	}
	beforeEvents := len(eventsForRun(t, svc, testRunID))

	// owner/epoch 一致但租约已过期：withFencedRunTx 必须拒绝写入并返回 ErrStaleLease。
	if _, err := svc.withFencedRunTx(ctx, testRunID, "owner-1", 1, func(_ *repository.Store, _ *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		return nil, emit(agentdto.EventMessageDelta, map[string]any{"delta": "should-not-write"})
	}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("过期租约写入应返回 ErrStaleLease，实际: %v", err)
	}
	after, _, _ := svc.store.GetRun(ctx, testRunID)
	if after.Revision != before.Revision || len(eventsForRun(t, svc, testRunID)) != beforeEvents {
		t.Fatalf("过期租约拒写不得修改 revision 或事件: rev %d->%d events %d->%d",
			before.Revision, after.Revision, beforeEvents, len(eventsForRun(t, svc, testRunID)))
	}

	// 系统无 owner 操作（用户主动 CancelRun）在租约已过期时仍可正常取消。
	snap, err := svc.CancelRun(ctx, "u1", testRunID)
	if err != nil || snap.Status != agentdto.RunStatusCancelled {
		t.Fatalf("系统取消过期租约 Run 失败: snap=%+v err=%v", snap, err)
	}
}

// TestSaveSessionSnapshotAndConcurrentStateMutationsPreserveFields 验证：
//  1. saveSessionSnapshot 与并发 runState 更新互不覆盖（零 Lost Update）；
//  2. HandleEvent 按真实返回错误记录指标标签（ok / stale_lease / error）。
func TestSaveSessionSnapshotAndConcurrentStateMutationsPreserveFields(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	metrics := observability.NewMetrics()
	_, svc := newTestService(t, ports)
	svc.metrics = metrics
	svc.closed.Store(true)
	ctx := context.Background()

	future := time.Now().UTC().Add(time.Minute)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.LeaseExpiresAt = &future
		state, err := parseRunState(run.StateJSON)
		if err != nil {
			t.Fatal(err)
		}
		state.Step = 4
		state.GeneratedMediaTasks = 2
		state.GeneratedVideoSecs = 12
		state.BudgetStoppedCode = stopCodeGenerationBudget
		state.ToolCorrections = map[string]agentdto.ToolCorrection{
			"get_node": {GroupID: "g1", Attempt: 2, MaxAttempts: 3, Status: "correcting"},
		}
		run.StateJSON = encodeRunState(state)
	})
	fence := testFence(testRunID)

	// 并发交错执行 saveSessionSnapshot、mutateStateFenced 与 HandleEvent(message_update)。
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 1; i <= 4; i++ {
			snap := fmt.Sprintf(`{"type":"session","rev":%d}`, i)
			if err := svc.saveSessionSnapshot(ctx, fence, snap); err != nil {
				errs <- err
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 1; i <= 4; i++ {
			if _, err := svc.mutateStateFenced(ctx, fence, nil, func(st *runState) {
				st.GeneratedMediaTasks++
			}); err != nil {
				errs <- err
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 1; i <= 4; i++ {
			ev := fmt.Sprintf(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"chunk-%d"}}`, i)
			if err := svc.HandleEvent(ctx, fence, agentdto.BridgeEventRequest{
				ProtocolVersion: 1, RunID: testRunID, Event: json.RawMessage(ev),
			}); err != nil {
				errs <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发状态修改失败: %v", err)
	}

	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found {
		t.Fatalf("读取 Run 失败: found=%v err=%v", found, err)
	}
	finalState, err := parseRunState(run.StateJSON)
	if err != nil {
		t.Fatalf("解析最终 state_json 失败: %v", err)
	}
	if finalState.SessionRevision != 4 {
		t.Fatalf("SessionRevision 丢失: got %d want 4", finalState.SessionRevision)
	}
	if finalState.GeneratedMediaTasks != 6 {
		t.Fatalf("并发累加 GeneratedMediaTasks 发生 Lost Update: got %d want 6", finalState.GeneratedMediaTasks)
	}
	if finalState.Step != 4 || finalState.GeneratedVideoSecs != 12 || finalState.BudgetStoppedCode != stopCodeGenerationBudget ||
		finalState.ToolCorrections["get_node"].Attempt != 2 {
		t.Fatalf("并发保存丢失了既有 runState 字段: %+v", finalState)
	}
	if finalState.ActiveMessageID == "" || !finalState.ActiveMessageStarted {
		t.Fatalf("message_update 状态更新丢失: %+v", finalState)
	}

	// 验证 HandleEvent 指标标签按实际结果分别统计 ok / stale_lease / error。
	if err := svc.HandleEvent(ctx, agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "wrong", LeaseEpoch: 9}, agentdto.BridgeEventRequest{
		ProtocolVersion: 1, RunID: testRunID, Event: json.RawMessage(`{"type":"unknown_ev"}`),
	}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("expected ErrStaleLease, got %v", err)
	}
	if err := svc.HandleEvent(ctx, fence, agentdto.BridgeEventRequest{
		ProtocolVersion: 99, RunID: testRunID, Event: json.RawMessage(`{"type":"unknown_ev"}`),
	}); err == nil {
		t.Fatal("expected protocol version error")
	}

	families, err := metrics.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]uint64{}
	for _, fam := range families {
		if fam.GetName() != "agent_bridge_request_duration_seconds" {
			continue
		}
		for _, m := range fam.GetMetric() {
			ep, res := "", ""
			for _, lp := range m.GetLabel() {
				if lp.GetName() == "endpoint" {
					ep = lp.GetValue()
				}
				if lp.GetName() == "result" {
					res = lp.GetValue()
				}
			}
			if ep == "event" {
				counts[res] = m.GetHistogram().GetSampleCount()
			}
		}
	}
	if counts["ok"] != 4 || counts["stale_lease"] != 1 || counts["error"] != 1 {
		t.Fatalf("HandleEvent 指标标签统计错误: got %+v want ok=4 stale_lease=1 error=1", counts)
	}
}

// TestParseRunStateCorruptedJSONFailsClosedAndFailRunPreservesRawState 验证 parseRunState fail-closed 语义。
func TestParseRunStateCorruptedJSONFailsClosedAndFailRunPreservesRawState(t *testing.T) {
	if state, err := parseRunState(""); err != nil || state == nil || state.AgentState == nil {
		t.Fatalf("空 state_json 应返回初始化状态: state=%+v err=%v", state, err)
	}
	if state, err := parseRunState("{not-valid-json"); err == nil || state != nil {
		t.Fatalf("损坏 state_json 必须显式返回错误而非静默归零: state=%+v err=%v", state, err)
	}

	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	rawCorrupted := `{"step":3,"generatedMediaTasks":`
	future := time.Now().UTC().Add(time.Minute)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.LeaseExpiresAt = &future
		run.StateJSON = rawCorrupted
	})
	fence := testFence(testRunID)

	if _, _, err := svc.loadActiveRunFenced(ctx, fence); err == nil {
		t.Fatal("loadActiveRunFenced 遇到损坏 state_json 必须 fail-closed 报错")
	}
	if _, err := svc.mutateStateFenced(ctx, fence, nil, func(st *runState) { st.Step = 1 }); err == nil {
		t.Fatal("mutateStateFenced 遇到损坏 state_json 必须 fail-closed 报错")
	}
	if _, err := svc.paymentSvc.ResolveTurn(ctx, agentdto.ActionIntent{
		Runtime: "api", RunID: testRunID, UserID: "u1", ProjectID: "p1", ConversationID: "c1",
	}, payment.MediaProposal{}, agentdto.SessionPermission{Mode: "auto", Version: 1}, &fence); err == nil {
		t.Fatal("resolveMediaTurn 遇到损坏 state_json 必须 fail-closed 报错，不得归零已用任务数")
	}

	// failRun 仍应能将损坏 Run 收敛为 failed，且保留原始损坏 state_json 不覆盖为空。
	if err := svc.failRun(testRunID, "owner-1", 1, "state_corrupted", "运行状态损坏"); err != nil {
		t.Fatalf("failRun 应允许收敛损坏 Run: %v", err)
	}
	after, _, _ := svc.store.GetRun(ctx, testRunID)
	if after.Status != agentdto.RunStatusFailed || after.StateJSON != rawCorrupted {
		t.Fatalf("failRun 应收敛为 failed 并保留原始 state_json: status=%s state=%q", after.Status, after.StateJSON)
	}
}

type orderedSpyBridge struct {
	mu          sync.Mutex
	orderMu     *sync.Mutex
	order       *[]string
	closeCalled bool
	deadline    time.Time
	hasDeadline bool
}

func (b *orderedSpyBridge) Open(_ context.Context, _ agentdto.RunLeaseFence, _ BridgeHandler, _ func()) (BridgeSession, error) {
	return BridgeSession{URL: "http://127.0.0.1:1", Token: "t", Close: func() {}}, nil
}

func (b *orderedSpyBridge) RenewRunSession(_ context.Context, _ string) error {
	return nil
}

func (b *orderedSpyBridge) Close(ctx context.Context) error {
	b.mu.Lock()
	b.closeCalled = true
	b.deadline, b.hasDeadline = ctx.Deadline()
	b.mu.Unlock()
	if b.order != nil {
		if b.orderMu != nil {
			b.orderMu.Lock()
			*b.order = append(*b.order, "bridge_close")
			b.orderMu.Unlock()
		} else {
			*b.order = append(*b.order, "bridge_close")
		}
	}
	return nil
}

// TestCloseConcurrentScheduleNoPanicAndFinishRunSessionReschedules 验证：
//  1. Close 与高并发 scheduleRun/recoverRun/scheduleResumeRun 交错执行零 WaitGroup panic、零竞态；
//  2. finishRunSession 在退出时精准零延迟重新调度 pendingReschedule[runID]，无忙轮询；
//  3. Close(timeout) 按单一截止时间先等待在途托管协程退出，最后关闭共享 Bridge Server。
func TestCloseConcurrentScheduleNoPanicAndFinishRunSessionReschedules(t *testing.T) {
	t.Run("concurrent Close and scheduleRun never panics", func(t *testing.T) {
		for round := 0; round < 20; round++ {
			ports, _, _, _, _, _ := newTestPorts()
			_, svc := newTestService(t, ports)

			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					<-start
					runID := fmt.Sprintf("run-race-%d-%d", round, idx)
					svc.scheduleRun(runID)
					svc.recoverRun(runID)
					svc.scheduleResumeRun(runID)
				}(i)
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				svc.Close(time.Second)
			}()
			close(start)
			wg.Wait()
		}
	})

	t.Run("finishRunSession reschedules pending run without busy polling", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		bridgePort := &testBridgePort{}
		script := writeFakeNodeScript(t, `process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");`)
		manager := runtime.NewManager(runtime.Config{
			NodeBinary: "node", RuntimeScript: script, MaxProcesses: 2, QueueTimeout: time.Second,
			NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
		})
		ports.Runtime.Bridge = bridgePort
		ports.Runtime.Processes = manager
		_, svc := newTestService(t, ports)
		ctx := context.Background()

		// 准备一条处于 queued 的 Run，并模拟当前正持有活跃 runSession 槽位。
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.Status = agentdto.RunStatusQueued
			run.LeaseOwner = ""
			run.LeaseEpoch = 0
			run.LeaseExpiresAt = nil
		})
		if !svc.tryStartRunSession(testRunID) {
			t.Fatal("tryStartRunSession 应成功占槽")
		}
		// 此时调用 scheduleResumeRun 不应直接运行，而是登记 pendingReschedule[testRunID]。
		svc.scheduleResumeRun(testRunID)
		svc.sessionsMu.Lock()
		pending := svc.pendingReschedule[testRunID]
		svc.sessionsMu.Unlock()
		if !pending {
			t.Fatal("活跃会话期间 scheduleResumeRun 应登记 pendingReschedule")
		}

		// finishRunSession 释放旧会话槽后应零延迟自动触发重调度并完成 Run。
		svc.finishRunSession(testRunID)
		waitFor(t, 5*time.Second, func() bool {
			run, found, err := svc.store.GetRun(ctx, testRunID)
			return err == nil && found && run.Status == agentdto.RunStatusCompleted
		}, "finishRunSession 应精准重调度并完成 queued Run")

		waitFor(t, 2*time.Second, func() bool {
			svc.sessionsMu.Lock()
			defer svc.sessionsMu.Unlock()
			return len(svc.sessions) == 0 && len(svc.pendingReschedule) == 0
		}, "完成后 sessions 与 pendingReschedule 均应清空")
	})

	t.Run("Close waits for managed workers before closing shared bridge within single deadline", func(t *testing.T) {
		var orderMu sync.Mutex
		order := make([]string, 0, 2)
		spyBridge := &orderedSpyBridge{orderMu: &orderMu, order: &order}
		ports, _, _, _, _, _ := newTestPorts()
		ports.Runtime.Bridge = spyBridge
		_, svc := newTestService(t, ports)

		entered := make(chan struct{})
		var panickedRecovered atomic.Bool
		if !svc.spawnManaged("agent_coordinator", func() {
			close(entered)
			<-svc.rootCtx.Done()
			time.Sleep(40 * time.Millisecond)
			orderMu.Lock()
			order = append(order, "worker_done")
			orderMu.Unlock()
		}) {
			t.Fatal("spawnManaged 应成功启动测试协程")
		}
		// 同时验证 spawnManaged 捕获协程 panic 不会拖垮进程。
		if !svc.spawnManaged("agent_coordinator", func() {
			panickedRecovered.Store(true)
			panic("simulated managed goroutine panic")
		}) {
			t.Fatal("spawnManaged 应成功启动 panic 校验协程")
		}
		<-entered

		startedAt := time.Now()
		timeout := 2 * time.Second
		svc.Close(timeout)
		elapsed := time.Since(startedAt)

		if !panickedRecovered.Load() {
			t.Fatal("panic 校验协程未执行")
		}
		spyBridge.mu.Lock()
		closeCalled := spyBridge.closeCalled
		hasDeadline := spyBridge.hasDeadline
		bridgeDeadline := spyBridge.deadline
		spyBridge.mu.Unlock()
		if !closeCalled || !hasDeadline {
			t.Fatalf("Close 必须带截止时间关闭共享 Bridge: called=%v hasDeadline=%v", closeCalled, hasDeadline)
		}
		if bridgeDeadline.After(startedAt.Add(timeout + 100*time.Millisecond)) {
			t.Fatalf("Bridge Close 必须共用单一截止时间，不得超时翻倍: deadline=%v started=%v", bridgeDeadline, startedAt)
		}
		if elapsed > time.Second {
			t.Fatalf("Close 应在协程退出后立即返回，耗时过长: %v", elapsed)
		}
		orderMu.Lock()
		gotOrder := strings.Join(order, "->")
		orderMu.Unlock()
		if gotOrder != "worker_done->bridge_close" {
			t.Fatalf("Close 关停顺序错误: got=%q want=worker_done->bridge_close", gotOrder)
		}
	})
}
