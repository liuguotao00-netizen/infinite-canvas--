package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// TestStaleBridgeFenceRejectedOnEventToolModelSnapshotAndBudgetStop 验证 W4-01：
// Run 租约被新实例接管（epoch 推进）后，旧会话持有的不可变 RunLeaseFence 调用全部回调
// （HandleEvent / HandleTool / HandleToolValidation / HandleModel / saveSessionSnapshot / markRunBudgetStopped）
// 必须严格返回 ErrStaleLease 且产生零业务副作用，绝不从 DB 重读新租约架空 Fencing。
func TestStaleBridgeFenceRejectedOnEventToolModelSnapshotAndBudgetStop(t *testing.T) {
	ports, modelStep, _, canvas, media, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	ctx := context.Background()
	insertActiveRun(t, svc, nil)
	addImageNode(canvas)
	setMediaPermission(t, svc, "request_approval")

	// 先在有效租约（owner-1, epoch=1）下创建一个 pending 媒体审批，用于验证旧 fence 调 markRunBudgetStopped 不会误失效它。
	validV1 := testFence(testRunID)
	stageResp, err := svc.HandleTool(ctx, validV1, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "pending-media-before-takeover", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"接管前的媒体审批","sourceNodeIds":[]}`),
	})
	if err != nil || stageResp.Details["code"] != "waiting_approval" {
		t.Fatalf("准备接管前媒体审批失败: resp=%+v err=%v", stageResp, err)
	}
	beforeEvents, err := svc.store.ListEventsAfter(ctx, testRunID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	beforeApplyCount := canvas.applyCount()
	beforeModelCalls := len(modelStep.snapshot())

	// 模拟新实例接管租约（owner-2, epoch=2）。
	future := time.Now().UTC().Add(time.Minute)
	if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).Updates(map[string]any{
		"lease_owner":      "owner-2",
		"lease_epoch":      int64(2),
		"lease_expires_at": future,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 旧实例（owner-1, epoch=1）所有回调均必须返回 ErrStaleLease。
	if err := svc.HandleEvent(ctx, validV1, agentdto.BridgeEventRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Event: json.RawMessage(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"stale-event"}}`),
	}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("HandleEvent 旧 fence 应返回 ErrStaleLease，实际: %v", err)
	}

	if _, err := svc.HandleTool(ctx, validV1, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "stale-tool-call", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"越权","content":"不应写入","sourceNodeIds":[]}`),
	}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("HandleTool 旧 fence 应返回 ErrStaleLease，实际: %v", err)
	}

	if _, err := svc.HandleToolValidation(ctx, validV1, agentdto.BridgeToolValidationRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "stale-val", Name: "create_text_node",
		Code: "invalid_arguments", Message: "missing title",
	}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("HandleToolValidation 旧 fence 应返回 ErrStaleLease，实际: %v", err)
	}

	if _, err := svc.HandleModel(ctx, validV1, agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
	}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("HandleModel 旧 fence 应返回 ErrStaleLease，实际: %v", err)
	}

	if err := svc.saveSessionSnapshot(ctx, validV1, `{"type":"session","stale":true}`); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("saveSessionSnapshot 旧 fence 应返回 ErrStaleLease，实际: %v", err)
	}

	if err := svc.markRunBudgetStopped(ctx, validV1, stopCodeAgentBudget, "旧实例越权停止预算"); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("markRunBudgetStopped 旧 fence 应返回 ErrStaleLease，实际: %v", err)
	}

	// 验证零副作用：无新事件、无画布写入、无模型调用、无媒体建单、无会话快照、Run 状态与 pending 审批卡未受污染。
	afterEvents, err := svc.store.ListEventsAfter(ctx, testRunID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterEvents) != len(beforeEvents) {
		t.Fatalf("旧 fence 回调写入了未授权事件: before=%d after=%d", len(beforeEvents), len(afterEvents))
	}
	if canvas.applyCount() != beforeApplyCount || len(modelStep.snapshot()) != beforeModelCalls || media.requestCount() != 0 {
		t.Fatalf("旧 fence 回调产生了业务副作用: canvas=%d model=%d media=%d", canvas.applyCount(), len(modelStep.snapshot()), media.requestCount())
	}
	if snapshot, found, err := svc.store.LatestPiSessionByRun(ctx, testRunID); err != nil || found || snapshot != nil {
		t.Fatalf("旧 fence 不得写入 Pi 会话快照: found=%v snapshot=%+v err=%v", found, snapshot, err)
	}
	run, _, err := svc.store.GetRun(ctx, testRunID)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := parseRunState(run.StateJSON)
	if state.BudgetStoppedCode != "" {
		t.Fatalf("旧 fence 不得写入 BudgetStoppedCode: %+v", state)
	}
	cards, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", "")
	if err != nil || len(cards) != 1 || cards[0].Approval.State != "pending" {
		t.Fatalf("旧 fence 不得失效 pending 审批卡: %+v err=%v", cards, err)
	}

	// 验证新实例有效 fence（owner-2, epoch=2）可正常写快照、写事件并执行预算停止且失效该审批卡。
	validV2 := agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: "owner-2", LeaseEpoch: 2}
	if err := svc.saveSessionSnapshot(ctx, validV2, `{"type":"session","valid":true}`); err != nil {
		t.Fatalf("有效 fence 写会话快照失败: %v", err)
	}
	if err := svc.markRunBudgetStopped(ctx, validV2, stopCodeAgentBudget, "新实例合法预算停止"); err != nil {
		t.Fatalf("有效 fence 写预算停止失败: %v", err)
	}
	cards, err = svc.store.ActionCards(ctx, "u1", "p1", "c1", "")
	if err != nil || len(cards) != 1 || cards[0].Approval.State != "invalidated" {
		t.Fatalf("有效 fence 预算停止应失效 pending 媒体审批卡: %+v err=%v", cards, err)
	}
}

// TestVideoAnalysisWorksWithDirectTextStep 验证 W4-01B：
// analyze_video 通过同步流式 ModelStepPort.ExecuteTextStep 完成多图视觉分析，
// 完整保留多图 image_url、ResponseFormat、MaxCreditsMicrocredits 与稳定幂等的 ClientTaskID。
func TestVideoAnalysisWorksWithDirectTextStep(t *testing.T) {
	ports, modelStep, catalog, _, _, _ := newTestPorts()
	video := newScriptedVideo(4000)
	ports.Video = video
	visionModel := agentdto.ResolvedModelInfo{
		RouteID: "route-vision", LogicalModelID: "vision-1", ChannelID: "ch-v", ModelKey: "vision-model",
		DisplayName: "Vision Model", Config: map[string]any{"channelId": "ch-v", "model": "vision-model"},
		SupportsImages: true, MaxImages: 4, SupportsNativeTools: true, ContextWindow: 128000, MaxTokens: 4096,
	}
	catalog.resolve = func(_ agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
		return visionModel, nil
	}
	catalog.textModels = []agentdto.ResolvedModelInfo{visionModel}
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{
			Text: `{"observation":"画面展示产品360度旋转与关键卖点字幕","reviews":[]}`,
		}, nil
	}
	_, svc := newTestService(t, ports)
	ctx := context.Background()

	req := agentdto.MediaAnalyzeRequest{
		UserID: "u1", ProjectID: "p1", NodeID: "v1",
		RunID: testRunID, CallID: "call-video-direct-1",
		AgentTurnID: "turn-video-1", MaxCredits: 50,
		Selection: agentdto.ModelSelection{LogicalModelID: "vision-1"},
		Question:  "总结视频核心镜头与文案",
	}
	res1, err := svc.AnalyzeVideo(ctx, req)
	if err != nil {
		t.Fatalf("AnalyzeVideo 失败: %v", err)
	}
	if okVal, _ := res1["ok"].(bool); stringValue(res1["stoppedReason"]) != videoStopCompleted || !okVal {
		t.Fatalf("AnalyzeVideo 应完整完成: %+v", res1)
	}
	if !strings.Contains(stringValue(res1["text"]), "产品360度旋转") {
		t.Fatalf("AnalyzeVideo 总结内容缺失: %+v", res1)
	}
	calls := modelStep.snapshot()
	if len(calls) == 0 {
		t.Fatal("AnalyzeVideo 未调用同步流式 ExecuteTextStep")
	}
	firstCall := calls[0]
	if firstCall.ClientTaskID == "" || firstCall.AgentTurnID != "turn-video-1" || firstCall.MaxCreditsMicrocredits != 50_000_000 {
		t.Fatalf("ExecuteTextStep 缺少幂等键/轮次/预算透传: %+v", firstCall)
	}
	if firstCall.Metadata["source"] != "video_analysis" {
		t.Fatalf("ExecuteTextStep 缺少视频分析元数据标记: %+v", firstCall.Metadata)
	}
	// 校验多图视觉内容块（image_url）完整保留。
	rawMessages, _ := json.Marshal(firstCall.Messages)
	if !strings.Contains(string(rawMessages), `"image_url"`) || !strings.Contains(string(rawMessages), "data:image/jpeg;base64,") {
		t.Fatalf("ExecuteTextStep 未携带多图视觉内容: %s", string(rawMessages))
	}

	// 同参数重放应生成稳定一致的 ClientTaskID。
	res2, err := svc.AnalyzeVideo(ctx, req)
	if err != nil || stringValue(res2["stoppedReason"]) != videoStopCompleted {
		t.Fatalf("AnalyzeVideo 重放失败: %+v err=%v", res2, err)
	}
	callsAfter := modelStep.snapshot()
	if len(callsAfter) < 2*len(calls) {
		t.Fatalf("重放调用次数异常: before=%d after=%d", len(calls), len(callsAfter))
	}
	if callsAfter[len(calls)].ClientTaskID != firstCall.ClientTaskID {
		t.Fatalf("ClientTaskID 不稳定: first=%q second=%q", firstCall.ClientTaskID, callsAfter[len(calls)].ClientTaskID)
	}
}

// TestModelGatewayStreamsViaDirectPortWithFence 验证 R4-01（决策 D4 做法 B）：
//   - HandleModel 仅首次流式到达落一次 EventMessageStart 检查点，后续 N 个 token 纯内存直推 EventBroker（0 PG 写事务），
//     步结束一次性持久化权威 EventMessageEnd（含完整 text & reasoning），且不写 active_task_id；
//   - 首包前失租立即取消 stepCtx 并返回 ErrStaleLease；流中途失租终态落库拦截返回 ErrStaleLease 且零污染。
func TestModelGatewayStreamsViaDirectPortWithFence(t *testing.T) {
	t.Run("streams ephemeral deltas with zero per-token PG writes and persists checkpoints", func(t *testing.T) {
		ports, modelStep, _, _, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		ctx := context.Background()
		insertActiveRun(t, svc, nil)
		deltaCh, unsubDelta := svc.Broker().SubscribeDelta(testRunID)
		defer unsubDelta()

		beforeRun, _, _ := svc.store.GetRun(ctx, testRunID)
		modelStep.executeCtx = func(_ context.Context, input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
			if input.IdempotencyKey == "" {
				t.Errorf("ModelStepInput.IdempotencyKey 不能为空")
			}
			onDelta("reasoning", "步骤一思考")
			for range 20 {
				onDelta("text", "字")
			}
			return agentdto.ModelStepResult{
				Text:      strings.Repeat("字", 20),
				Reasoning: "步骤一思考",
				Usage:     map[string]any{"inputTokens": 120, "outputTokens": 30, "totalTokens": 150},
			}, nil
		}

		resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
			ProtocolVersion: 1, RunID: testRunID,
			Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"打个招呼"}`)},
		})
		if err != nil || resp.ErrorCode != "" || resp.Text != strings.Repeat("字", 20) || resp.Reasoning != "步骤一思考" {
			t.Fatalf("同步流式 HandleModel 返回异常: resp=%+v err=%v", resp, err)
		}
		run, _, err := svc.store.GetRun(ctx, testRunID)
		if err != nil {
			t.Fatal(err)
		}
		if run.ActiveTaskID != "" {
			t.Fatalf("同步流式模型步不应写 active_task_id: %q", run.ActiveTaskID)
		}
		// 21 次 token 回调不应产生 21 次 Run revision 递增（仅有步骤进入+尝试+message_start+message_end 等有限检查点事务）。
		if deltaRev := run.Revision - beforeRun.Revision; deltaRev > 6 {
			t.Fatalf("流式热路径不应每 token 写 PG: revision 增长了 %d 次", deltaRev)
		}

		var reasoningDeltas, textDeltas []string
		messageIDs := map[string]bool{}
		for len(deltaCh) > 0 {
			d := <-deltaCh
			messageIDs[d.MessageID] = true
			if d.Kind == "reasoning" {
				reasoningDeltas = append(reasoningDeltas, d.Delta)
			} else if d.Kind == "text" {
				textDeltas = append(textDeltas, d.Delta)
			}
		}
		if strings.Join(reasoningDeltas, "") != "步骤一思考" || strings.Join(textDeltas, "") != strings.Repeat("字", 20) {
			t.Fatalf("临时流式增量内容不匹配: reasoning=%v text=%v", reasoningDeltas, textDeltas)
		}
		if len(messageIDs) != 1 || messageIDs[""] {
			t.Fatalf("同一步骤的流式增量必须共享非空 messageId: %v", messageIDs)
		}

		events, err := svc.store.ListEventsAfter(ctx, testRunID, 0, 200)
		if err != nil {
			t.Fatal(err)
		}
		var startCount, endCount int
		for _, ev := range events {
			if ev.Kind == agentdto.EventMessageDelta || ev.Kind == agentdto.EventReasoningDelta {
				t.Fatalf("临时流式 delta 不得落 PG 事件表: %+v", ev)
			}
			var payload map[string]any
			_ = json.Unmarshal([]byte(ev.PayloadJSON), &payload)
			switch ev.Kind {
			case agentdto.EventMessageStart:
				startCount++
				if !messageIDs[stringValue(payload["messageId"])] {
					t.Fatalf("message_start messageId 与临时流不一致: %+v", payload)
				}
			case agentdto.EventMessageEnd:
				endCount++
				if stringValue(payload["text"]) != strings.Repeat("字", 20) || stringValue(payload["reasoning"]) != "步骤一思考" {
					t.Fatalf("message_end 权威内容不完整: %+v", payload)
				}
			}
		}
		if startCount != 1 || endCount != 1 {
			t.Fatalf("期望 1 条 message_start 与 1 条 message_end 检查点，实际 start=%d end=%d", startCount, endCount)
		}
	})

	t.Run("cancels stepCtx on first delta when lease lost and blocks message_end on mid-stream takeover", func(t *testing.T) {
		// 子场景 A：首包写入 message_start 检查点时租约已丢失 → 立即取消 stepCtx 并返回 ErrStaleLease。
		{
			ports, modelStep, _, _, _, _ := newTestPorts()
			db, svc := newTestService(t, ports)
			ctx := context.Background()
			insertActiveRun(t, svc, nil)

			var stepCanceled atomic.Bool
			modelStep.executeCtx = func(stepCtx context.Context, _ agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
				if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).Updates(map[string]any{
					"lease_owner":      "owner-2",
					"lease_epoch":      int64(2),
					"lease_expires_at": time.Now().UTC().Add(time.Minute),
				}).Error; err != nil {
					return agentdto.ModelStepResult{}, err
				}
				onDelta("text", "失租首包应被拦截")
				if stepCtx.Err() != nil {
					stepCanceled.Store(true)
				}
				return agentdto.ModelStepResult{}, stepCtx.Err()
			}

			_, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
				ProtocolVersion: 1, RunID: testRunID,
				Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"长回答"}`)},
			})
			if !errors.Is(err, ErrStaleLease) {
				t.Fatalf("首包失租必须返回 ErrStaleLease，实际: %v", err)
			}
			if !stepCanceled.Load() {
				t.Fatal("首包检查点检测到 ErrStaleLease 后必须立即取消 stepCtx 中断上游流")
			}
			events, _ := svc.store.ListEventsAfter(ctx, testRunID, 0, 200)
			for _, ev := range events {
				if ev.Kind == agentdto.EventMessageStart || strings.Contains(ev.PayloadJSON, "失租首包应被拦截") {
					t.Fatalf("失租后的检查点或增量不得落库: %+v", ev)
				}
			}
		}

		// 子场景 B：首包写完 message_start 后流中途失租 → 整步终态 message_end 被 fence 拦截返回 ErrStaleLease，绝不落库权威正文。
		{
			ports, modelStep, _, _, _, _ := newTestPorts()
			db, svc := newTestService(t, ports)
			ctx := context.Background()
			insertActiveRun(t, svc, nil)

			modelStep.executeCtx = func(_ context.Context, _ agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
				onDelta("text", "第一段")
				if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).Updates(map[string]any{
					"lease_owner":      "owner-2",
					"lease_epoch":      int64(2),
					"lease_expires_at": time.Now().UTC().Add(time.Minute),
				}).Error; err != nil {
					return agentdto.ModelStepResult{}, err
				}
				onDelta("text", "第二段应被拦截")
				return agentdto.ModelStepResult{Text: "第一段第二段应被拦截"}, nil
			}

			_, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
				ProtocolVersion: 1, RunID: testRunID,
				Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"长回答"}`)},
			})
			if !errors.Is(err, ErrStaleLease) {
				t.Fatalf("流中途失租终态提交必须返回 ErrStaleLease，实际: %v", err)
			}
			events, _ := svc.store.ListEventsAfter(ctx, testRunID, 0, 200)
			for _, ev := range events {
				if ev.Kind == agentdto.EventMessageEnd || strings.Contains(ev.PayloadJSON, "第二段应被拦截") {
					t.Fatalf("失租后的 message_end 不得落库: %+v", ev)
				}
			}
		}
	})
}

// TestActiveTaskIDsMultiTaskTrackAndCancel 验证 ActiveTaskIDs 列表维护、active_task_id 向下投影，
// 以及 CancelRun / failRun / expireWaitingCall 时全量遍历取消在途任务。
func TestActiveTaskIDsMultiTaskTrackAndCancel(t *testing.T) {
	ctx := context.Background()

	t.Run("CancelRun cancels all tracked ActiveTaskIDs and scalar projection", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			st, _ := parseRunState(run.StateJSON)
			projected := appendActiveTaskID(st, "task-a")
			projected = appendActiveTaskID(st, "task-b")
			run.StateJSON = encodeRunState(st)
			run.ActiveTaskID = projected
		})
		if run, _, _ := svc.store.GetRun(ctx, testRunID); run.ActiveTaskID != "task-b" {
			t.Fatalf("active_task_id 应向下投影末项 task-b，实际: %q", run.ActiveTaskID)
		}

		snap, err := svc.CancelRun(ctx, "u1", testRunID)
		if err != nil || snap.Status != agentdto.RunStatusCancelled {
			t.Fatalf("CancelRun failed: snap=%+v err=%v", snap, err)
		}
		if len(media.canceled) != 2 || media.canceled[0] != "task-a" || media.canceled[1] != "task-b" {
			t.Fatalf("CancelRun 应遍历取消全部 ActiveTaskIDs，实际: %v", media.canceled)
		}
		after, _, _ := svc.store.GetRun(ctx, testRunID)
		st, _ := parseRunState(after.StateJSON)
		if after.ActiveTaskID != "" || len(st.ActiveTaskIDs) != 0 {
			t.Fatalf("CancelRun 后应清空 ActiveTaskID 与 ActiveTaskIDs: scalar=%q list=%v", after.ActiveTaskID, st.ActiveTaskIDs)
		}
	})

	t.Run("failRun cancels all tracked ActiveTaskIDs", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			st, _ := parseRunState(run.StateJSON)
			appendActiveTaskID(st, "task-f1")
			projected := appendActiveTaskID(st, "task-f2")
			run.StateJSON = encodeRunState(st)
			run.ActiveTaskID = projected
		})
		if err := svc.failRun(testRunID, "owner-1", 1, "boom", "失败"); err != nil {
			t.Fatalf("failRun failed: %v", err)
		}
		if len(media.canceled) != 2 || media.canceled[0] != "task-f1" || media.canceled[1] != "task-f2" {
			t.Fatalf("failRun 应遍历取消全部 ActiveTaskIDs，实际: %v", media.canceled)
		}
	})

	t.Run("expireWaitingCall cancels all tracked ActiveTaskIDs", func(t *testing.T) {
		ports, _, _, _, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		now := time.Now().UTC()
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			st, _ := parseRunState(run.StateJSON)
			appendActiveTaskID(st, "task-w1")
			projected := appendActiveTaskID(st, "task-w2")
			run.Status = agentdto.RunStatusWaitingInput
			run.WaitingCallID = "wait-exp-tasks"
			run.StateJSON = encodeRunState(st)
			run.ActiveTaskID = projected
		})
		waiting := &agentmodel.WaitingCall{
			ID: "wait-exp-tasks", UserID: "u1", ProjectID: "p1", ConversationID: "c1",
			Runtime: "api", RunID: testRunID, CallID: "call-w", ToolName: "present_choices",
			FormID: "form-w", FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting,
			ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
		}
		if err := svc.store.CreateWaitingCall(ctx, waiting); err != nil {
			t.Fatal(err)
		}
		svc.expireWaitingCall(ctx, waiting, now)
		if len(media.canceled) != 2 || media.canceled[0] != "task-w1" || media.canceled[1] != "task-w2" {
			t.Fatalf("expireWaitingCall 应遍历取消全部 ActiveTaskIDs，实际: %v", media.canceled)
		}
	})

	t.Run("removeActiveTaskIDs preserves sibling tasks and updates scalar projection", func(t *testing.T) {
		st := &runState{}
		if p := appendActiveTaskID(st, "t1"); p != "t1" {
			t.Fatalf("want t1 got %q", p)
		}
		if p := appendActiveTaskID(st, "t2"); p != "t2" {
			t.Fatalf("want t2 got %q", p)
		}
		if p := appendActiveTaskID(st, "t3"); p != "t3" {
			t.Fatalf("want t3 got %q", p)
		}
		if p := removeActiveTaskIDs(st, []string{"t3"}); p != "t2" || len(st.ActiveTaskIDs) != 2 {
			t.Fatalf("remove t3: projected=%q list=%v", p, st.ActiveTaskIDs)
		}
		if p := removeActiveTaskIDs(st, []string{"t1", "t2"}); p != "" || len(st.ActiveTaskIDs) != 0 {
			t.Fatalf("remove all: projected=%q list=%v", p, st.ActiveTaskIDs)
		}
	})
}

// TestExternalTurnBudgetCeilingNeverRises 验证 W4-04 与统一预算语义：
//  1. 积分上限（必填正数）严格取最小值只降不升（100 → 50 → 80 绝不回升到 80），超限必触发人工确认；
//  2. 任务数/视频秒数 0 统一表示不限制：confirmed=0 时外部请求 0 保持不限制，外部自报正数主动收紧不强拦，
//     但一旦收紧为正上限后同样不可回升。
func TestExternalTurnBudgetCeilingNeverRises(t *testing.T) {
	// 1. 纯函数边界矩阵验证 mergeExternalCreditsLimit 与 mergeExternalOptionalLimit。
	if lim, changed, confirm := mergeExternalCreditsLimit(50, 100, 80); lim != 50 || changed || !confirm {
		t.Fatalf("收紧后抬高请求(50->80)必须保持50且要求确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalCreditsLimit(100, 100, 150); lim != 100 || changed || !confirm {
		t.Fatalf("正预算超 confirmedMicro(100->150)必须保持100且要求确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalCreditsLimit(100, 100, 50); lim != 50 || !changed || !confirm {
		t.Fatalf("收紧(100->50)必须降到50且要求确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalCreditsLimit(50, 100, 0); lim != 50 || changed || confirm {
		t.Fatalf("请求0必须保留已有收紧上限50且不触发额外确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(0, 0, 0); lim != 0 || changed || confirm {
		t.Fatalf("可选上限 0+0+0 必须保持不限制且不强拦: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(0, 0, 5); lim != 5 || !changed || confirm {
		t.Fatalf("用户不限制时外部主动收紧(0->5)应记录 5 且不强拦: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(5, 0, 8); lim != 5 || changed || !confirm {
		t.Fatalf("已收紧可选上限(5->8)不得回升且需确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(5, 0, 0); lim != 5 || changed || confirm {
		t.Fatalf("已收紧可选上限遇请求0应保持5且不额外拦截: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}

	// 2. 端到端场景：100 → 50 → 80 上限绝不抬高且超限触发确认；existing==confirmed 传超 confirmed 必触发确认。
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	addImageNode(canvas)
	ctx := context.Background()
	media.quoteAmount = 120_000

	// 会话 1：100 → 50 → 80。
	setMediaPermissionLimits(t, svc, "auto", 100_000_000, 10, 60)
	first, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-ceil", CallID: "ceil-100", Name: "generate_image",
		Budget: 100, MaxGenerationTasks: 10, MaxVideoSeconds: 60,
		Args: map[string]any{"prompt": "首次100", "sourceNodeIds": []any{}},
	})
	if err != nil || first.Attempt.State != "completed" || media.requestCount() != 1 {
		t.Fatalf("首次100积分内应自动执行: %+v reqs=%d err=%v", first, media.requestCount(), err)
	}
	tight, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-ceil", CallID: "ceil-50", Name: "generate_image",
		Budget: 50, MaxGenerationTasks: 5, MaxVideoSeconds: 30,
		Args: map[string]any{"prompt": "收紧50", "sourceNodeIds": []any{}},
	})
	if err != nil || tight.Approval.State != "pending" || media.requestCount() != 1 {
		t.Fatalf("收紧到50必须触发确认: %+v reqs=%d err=%v", tight, media.requestCount(), err)
	}
	rejectPendingCard(t, svc, "ceil-50")

	rise80, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-ceil", CallID: "ceil-80", Name: "generate_image",
		Budget: 80, MaxGenerationTasks: 8, MaxVideoSeconds: 45,
		Args: map[string]any{"prompt": "试图抬回80", "sourceNodeIds": []any{}},
	})
	if err != nil || rise80.Approval.State != "pending" || media.requestCount() != 1 {
		t.Fatalf("收紧50后再传80必须触发人工确认且不自动扣费: %+v reqs=%d err=%v", rise80, media.requestCount(), err)
	}
	riseCmd := decodePaymentCommand(t, rise80)
	if riseCmd.Authorization.MaxCreditsMicrocredits != 50_000_000 || riseCmd.Authorization.MaxGenerationTasks != 5 || riseCmd.Authorization.MaxVideoSeconds != 30 {
		t.Fatalf("外部预算上限被抬高: %+v", riseCmd.Authorization)
	}

	// 会话 2：existing == confirmed == 30 积分，传入 40 积分必须触发确认弹窗。
	cur, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c-confirmed"}, false)
	if err != nil {
		t.Fatal(err)
	}
	cur.Mode = "auto"
	cur.MaxCreditsMicrocredits = 30_000_000
	if _, err := svc.SessionAccess(ctx, "u1", cur, true); err != nil {
		t.Fatal(err)
	}
	ok30, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c-confirmed", Execution: "exec-c2", CallID: "ok-30", Name: "generate_image",
		Budget: 30, Args: map[string]any{"prompt": "确认额度内", "sourceNodeIds": []any{}},
	})
	if err != nil || ok30.Attempt.State != "completed" || media.requestCount() != 2 {
		t.Fatalf("确认30积分内应自动执行: %+v reqs=%d err=%v", ok30, media.requestCount(), err)
	}
	over40, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c-confirmed", Execution: "exec-c2", CallID: "over-40", Name: "generate_image",
		Budget: 40, Args: map[string]any{"prompt": "超出确认30", "sourceNodeIds": []any{}},
	})
	if err != nil || over40.Approval.State != "pending" || media.requestCount() != 2 {
		t.Fatalf("正预算超 confirmedMicro(40>30) 必触发确认弹窗: %+v reqs=%d err=%v", over40, media.requestCount(), err)
	}
	if cmd := decodePaymentCommand(t, over40); cmd.Authorization.MaxCreditsMicrocredits != 30_000_000 {
		t.Fatalf("超确认上限卡未保持30冻结上限: %+v", cmd.Authorization)
	}
}

// TestSetPermissionClosesWaitingsAndWakesRun 验证 W4-04：
// 权限变更时同时失效 pending 以及 approved+ready（未执行）旧审批，消除状态割裂，
// 关闭关联 waiting_call 为 ready 并将停驻在 waiting_approval 的 API Run 唤醒为 queued。
func TestSetPermissionClosesWaitingsAndWakesRun(t *testing.T) {
	runCase := func(t *testing.T, approveBeforePermChange bool) {
		t.Helper()
		ports, _, _, _, _, _ := newTestPorts()
		db, svc := newTestService(t, ports)
		svc.closed.Store(true) // 禁止测试中异步拉起真实子进程，只校验 DB 唤醒状态。
		ctx := context.Background()
		insertActiveRun(t, svc, nil)

		resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "perm-wake-call", Name: "create_text_node",
			Arguments: json.RawMessage(`{"title":"待审批节点","content":"内容","sourceNodeIds":[]}`),
		})
		if err != nil || resp.Details["code"] != "waiting_approval" {
			t.Fatalf("登记审批失败: resp=%+v err=%v", resp, err)
		}
		cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
		if err != nil || len(cards) != 1 {
			t.Fatalf("读取审批卡失败: %+v err=%v", cards, err)
		}
		card := cards[0]
		if approveBeforePermChange {
			// 模拟已批准但尚未执行（approved + ready）的中间态。
			if err := svc.store.DecideAction(ctx, "u1", agentdto.ActionDecision{
				ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
				Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "pre-approve-perm",
			}, "approved", time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
		}
		// 让 Run 停驻在 waiting_approval（释放租约）。
		if err := svc.completeRun(testRunID, "owner-1", 1); err != nil {
			t.Fatalf("park run failed: %v", err)
		}
		parked, _, _ := svc.store.GetRun(ctx, testRunID)
		if parked.Status != agentdto.RunStatusWaitingApproval {
			t.Fatalf("Run 应停驻在 waiting_approval，实际: %s", parked.Status)
		}

		// 用户修改会话权限。
		perm, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
		if err != nil {
			t.Fatal(err)
		}
		perm.Mode = "auto"
		if _, err := svc.SessionAccess(ctx, "u1", perm, true); err != nil {
			t.Fatalf("SessionAccess 更新权限失败: %v", err)
		}

		// 1. 审批与尝试状态完全一致收敛：Approval=invalidated 且 Attempt=closed（杜绝 approved/closed 割裂）。
		afterCards, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
		if err != nil || len(afterCards) != 1 {
			t.Fatalf("读取更新后审批卡失败: %+v err=%v", afterCards, err)
		}
		if afterCards[0].Approval.State != "invalidated" || afterCards[0].Attempt.State != "closed" {
			t.Fatalf("权限变更后审批/尝试状态割裂: approval=%s attempt=%s", afterCards[0].Approval.State, afterCards[0].Attempt.State)
		}
		// 2. 关联 WaitingCall 已收敛为 ready 并带 invalidated 恢复载荷。
		waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
		if err != nil || !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusReady {
			t.Fatalf("权限变更未关闭关联 waiting: found=%v waiting=%+v err=%v", found, waiting, err)
		}
		var resume agentdto.WorkResumePayload
		if err := json.Unmarshal([]byte(waiting.ResumeJSON), &resume); err != nil || resume.Approval == nil || resume.Approval.Decision != "invalidated" {
			t.Fatalf("waiting 恢复载荷异常: raw=%s err=%v", waiting.ResumeJSON, err)
		}
		// 3. 停驻在 waiting_approval 的 API Run 已被原子唤醒为 queued。
		woken, _, err := svc.store.GetRun(ctx, testRunID)
		if err != nil {
			t.Fatal(err)
		}
		if woken.Status != agentdto.RunStatusQueued {
			t.Fatalf("权限变更后停驻 Run 未被唤醒为 queued: status=%s", woken.Status)
		}
		// 核实 DB 中无残留活跃 waiting。
		var openCount int64
		_ = db.Model(&agentmodel.WaitingCall{}).Where("id = ? AND status = ?", waiting.ID, agentdto.WaitingCallStatusWaiting).Count(&openCount)
		if openCount != 0 {
			t.Fatalf("不应残留 waiting 状态的等待调用")
		}
	}

	t.Run("pending approval invalidated closes waiting and wakes run", func(t *testing.T) {
		runCase(t, false)
	})
	t.Run("approved ready approval invalidated without split state and wakes run", func(t *testing.T) {
		runCase(t, true)
	})
}

// TestRecoveryWorkerDoesNotBlockOnSlowReplay 验证 W4-04：
// 恢复主循环遇到耗时的 approved+ready 重放时通过有界异步并发派发，
// 绝不阻塞后续过期 pending 审批的及时关闭。
func TestRecoveryWorkerDoesNotBlockOnSlowReplay(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	addImageNode(canvas)
	ctx := context.Background()

	// 卡片 1：未过期的 approved + ready 媒体审批（模拟耗时重放）。
	slowCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c-slow", Execution: "exec-slow", CallID: "call-slow", Name: "generate_image",
		Args: map[string]any{"nodeId": "img1", "prompt": "慢重放", "sourceNodeIds": []any{}},
	})
	if err != nil {
		t.Fatalf("stage slow card: %v", err)
	}
	if err := svc.store.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: slowCard.Approval.ID, ProjectID: "p1", ConversationID: "c-slow",
		Version: slowCard.Intent.Version, Digest: slowCard.Intent.Digest, Decision: "approved", Key: "slow-key",
	}, "approved", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// 卡片 2：另一会话的已过期 pending 审批（不应被慢重放阻塞）。
	expiredCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c-exp", Execution: "exec-exp", CallID: "call-exp", Name: "create_text_node",
		Args: map[string]any{"title": "过期卡", "content": "内容", "sourceNodeIds": []any{}},
	})
	if err != nil {
		t.Fatalf("stage expired card: %v", err)
	}
	if err := db.Model(&agentmodel.Approval{}).Where("id = ?", expiredCard.Approval.ID).
		Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	media.onCreate = func(callCtx context.Context, _ agentdto.MediaTaskRequest) error {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return nil
		case <-callCtx.Done():
			return callCtx.Err()
		}
	}

	begin := time.Now()
	svc.observePendingDeliveries(ctx, time.Now().UTC())
	elapsed := time.Since(begin)
	if elapsed > 500*time.Millisecond {
		close(release)
		t.Fatalf("observePendingDeliveries 被慢重放阻塞: elapsed=%v", elapsed)
	}

	// 慢重放仍在阻塞时，过期 pending 审批必须已经立即关闭。
	expRows, err := svc.store.ActionCards(ctx, "u1", "p1", "c-exp", expiredCard.Approval.ID)
	if err != nil || len(expRows) != 1 || expRows[0].Approval.State != "expired" {
		close(release)
		t.Fatalf("过期审批未在慢重放期间被及时关闭: %+v err=%v", expRows, err)
	}

	// 确认慢重放已异步启动，然后放行并等待其正常完成。
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("慢重放异步任务未启动")
	}
	close(release)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c-slow", slowCard.Approval.ID)
		if len(rows) == 1 && rows[0].Attempt.State == "completed" {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c-slow", slowCard.Approval.ID)
	t.Fatalf("放行后慢重放未完成: %+v", rows)
}

// TestW4BoundaryGuardsReviseCacheFollowupAndAccount 验证 W4-04 其余关键边界修复：
//   - ReviseAction 同步预算三维度并刷新 API agent_tool_calls 与 SSE 事件到新 approvalId；
//   - DecideAction 媒体成功分支立即释放 followup_owner；
//   - ReadCache 在写工具执行成功后立即失效（不返回过期缓存）；
//   - QueryPlatformTool 与 SessionAccess(save=true) 拦截停用账号。
func TestW4BoundaryGuardsReviseCacheFollowupAndAccount(t *testing.T) {
	t.Run("ReviseAction updates API tool call and SSE event and DecideAction releases followup", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		ctx := context.Background()
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.MaxCredits = 50
			run.MaxGenerationTasks = 3
			run.MaxVideoSeconds = 15
		})
		addImageNode(canvas)
		setMediaPermission(t, svc, "request_approval")

		resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "revise-media-1", Name: "generate_image",
			Arguments: json.RawMessage(`{"nodeId":"img1","prompt":"原始提示词","sourceNodeIds":[]}`),
		})
		if err != nil || resp.Details["code"] != "waiting_approval" {
			t.Fatalf("登记媒体审批失败: %+v err=%v", resp, err)
		}
		cards, _ := svc.ListActions(ctx, "u1", "p1", "c1")
		if len(cards) != 1 {
			t.Fatalf("cards=%+v", cards)
		}
		oldCard := cards[0]
		revised, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: oldCard.Approval.ID,
			Version: oldCard.Intent.Version, Digest: oldCard.Intent.Digest,
			Args: map[string]any{"prompt": "修订后提示词"},
		})
		if err != nil || revised.Approval.ID == oldCard.Approval.ID {
			t.Fatalf("ReviseAction 失败: %+v err=%v", revised, err)
		}
		revCmd := decodePaymentCommand(t, revised)
		if revCmd.Authorization.MaxGenerationTasks != 3 || revCmd.Authorization.MaxVideoSeconds != 15 {
			t.Fatalf("ReviseAction 丢失任务/视频预算上限: %+v", revCmd.Authorization)
		}
		// API agent_tool_calls 必须刷新为新 approvalId，SSE 事件包含新审批挂起记录。
		tc, found, err := svc.store.GetToolCall(ctx, testRunID, "revise-media-1")
		if err != nil || !found || !strings.Contains(tc.ResultJSON, revised.Approval.ID) {
			t.Fatalf("ReviseAction 未刷新 agent_tool_calls 到新 approvalId: found=%v tc=%+v err=%v", found, tc, err)
		}
		events, _ := svc.store.ListEventsAfter(ctx, testRunID, 0, 200)
		sawRevisedEvent := false
		for _, ev := range events {
			if strings.Contains(ev.PayloadJSON, revised.Approval.ID) {
				sawRevisedEvent = true
				break
			}
		}
		if !sawRevisedEvent {
			t.Fatalf("ReviseAction 未写入包含新 approvalId=%s 的 SSE 事件", revised.Approval.ID)
		}

		// 批准媒体卡后，followup_owner 必须立即释放（不残留 30s TTL）。
		if err := svc.completeRun(testRunID, "owner-1", 1); err != nil {
			t.Fatal(err)
		}
		decided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: revised.Approval.ID,
			Version: revised.Intent.Version, Digest: revised.Intent.Digest, Decision: "approved", Key: "approve-rev-1",
		})
		if err != nil || decided.Attempt.State != "completed" || media.requestCount() != 1 {
			t.Fatalf("批准修订卡失败: %+v reqs=%d err=%v", decided, media.requestCount(), err)
		}
		reloaded, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", revised.Approval.ID)
		if len(reloaded) != 1 || reloaded[0].Intent.FollowupOwner != "" ||
			(reloaded[0].Intent.FollowupExpiresAt != nil && reloaded[0].Intent.FollowupExpiresAt.After(time.Now().UTC().Add(time.Second))) {
			t.Fatalf("DecideAction 媒体成功后未释放 followup 租约: %+v", reloaded)
		}
	})

	t.Run("ReadCache invalidates after successful write tool", func(t *testing.T) {
		ports, _, _, canvas, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		ctx := context.Background()
		insertActiveRun(t, svc, nil)
		svc.sessionsMu.Lock()
		svc.sessions[testRunID] = &runSession{readCache: agentservice.NewReadCache()}
		svc.sessionsMu.Unlock()
		defer svc.finishRunSession(testRunID)
		setMediaPermission(t, svc, "auto")

		// 第一次只读 get_canvas_summary 命中并写入 ReadCache。
		r1, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "read-1", Name: "get_canvas_summary",
			Arguments: json.RawMessage(`{}`),
		})
		if err != nil || r1.IsError {
			t.Fatalf("首次 get_canvas_summary 失败: %+v err=%v", r1, err)
		}
		readCache := svc.readCacheForRun(testRunID)
		cacheKey := map[string]any{"revision": int64(1), "policy": int64(1), "user": "u1", "project": "p1", "arguments": map[string]any{}}
		if _, hit := readCache.Replay("get_canvas_summary", cacheKey); !hit {
			t.Fatal("首次 get_canvas_summary 后 ReadCache 应已缓存该只读结果")
		}

		// 执行写工具成功：必须立即失效 ReadCache（不再反向滞留旧缓存）！
		w1, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "write-1", Name: "create_text_node",
			Arguments: json.RawMessage(`{"title":"新节点","content":"触发缓存失效","sourceNodeIds":[]}`),
		})
		if err != nil || w1.IsError || canvas.applyCount() != 1 {
			t.Fatalf("写工具应成功执行: %+v apply=%d err=%v", w1, canvas.applyCount(), err)
		}
		if _, hit := readCache.Replay("get_canvas_summary", cacheKey); hit {
			t.Fatal("写工具成功后 ReadCache 必须立即失效，不得继续命中旧缓存")
		}

		// 再次 get_canvas_summary 必须返回包含新节点的最新结果。
		r3, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "read-3", Name: "get_canvas_summary",
			Arguments: json.RawMessage(`{}`),
		})
		if err != nil || r3.IsError {
			t.Fatalf("写后再次 get_canvas_summary 失败: %+v err=%v", r3, err)
		}
		r3Raw, _ := json.Marshal(r3.Content)
		if !strings.Contains(string(r3Raw), "新节点") {
			t.Fatalf("重新读取的画布结果未包含新写入节点: %s", string(r3Raw))
		}
	})

	t.Run("QueryPlatformTool and SessionAccess save reject disabled account", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		ports.UserGuard = &fakeUserGuard{active: false}
		_, svc := newTestService(t, ports)
		ctx := context.Background()

		if _, err := svc.QueryPlatformTool(ctx, "u1", agentdto.PlatformQuery{
			ProjectID: "p1", ConversationID: "c1", Execution: "exec-q1", CallID: "call-q1", Name: "get_canvas_summary",
		}); err == nil {
			t.Fatal("停用账号应被 QueryPlatformTool 拦截")
		} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAccountDisabled {
			t.Fatalf("QueryPlatformTool 错误码异常: %v", err)
		}

		if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
			ProjectID: "p1", ConversationID: "c1", Mode: "auto", MaxCreditsMicrocredits: 200_000_000,
		}, true); err == nil {
			t.Fatal("停用账号应被 SessionAccess 写模式拦截")
		} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAccountDisabled {
			t.Fatalf("SessionAccess 错误码异常: %v", err)
		}

		// 同时验证未导出依赖编译：确保 repository 包在外部预算测试中有效。
		if _, _, err := repository.New(svc.store.DB()).GetTurnBudget(ctx, "missing"); err != nil {
			t.Fatalf("GetTurnBudget 异常: %v", err)
		}
	})
}
