package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/testutil/testdb"
)

// TestMultiWaitBarrier_FourParallelImages_NoEarlyWakeAndNoCancelledDeferred 验证：
// 同一 assistant turn 并列发出 4 个 generate_image（auto 模式），后 2 个快速 429 失败、前 2 个稍后完成时：
//  1. registerAutoMediaWait 保留队首活跃 waiting_call_id，不被后序覆盖；
//  2. 后 2 个快速失败立即落 tool_failed，但因前 2 个仍在 waiting，屏障保持 waiting_media 绝不提前唤醒 Run；
//  3. 即便 Pi 退出进入 completeRun 时存在已失败与仍在途混合的等待行，completeRun 自动对齐活跃等待停驻，绝不错标 tool_deferred(cancelled)；
//  4. 直到前 2 个全部完成后才将 Run 置为 queued，且恢复时一次性消费并组装全部 4 条真实成功/失败回执，收尾统一标为 resumed。
func TestMultiWaitBarrier_FourParallelImages_NoEarlyWakeAndNoCancelledDeferred(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	canvas := newFakeCanvas()
	media := newAsyncMediaStub(db)
	svc := newAsyncTestServiceOnDB(t, db, canvas, media)
	// 禁用自动拉起真实 Node 子进程，由测试受控驱动恢复步骤与断言。
	svc.closed.Store(true)

	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "conv-barrier", Mode: "auto", MaxCreditsMicrocredits: 50_000_000,
	}, true); err != nil {
		t.Fatalf("set auto permission: %v", err)
	}
	runID := "run-barrier-4img"
	insertE2EActiveRun(t, svc, runID, "conv-barrier")
	if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", runID).Update("budget_permission_version", 1).Error; err != nil {
		t.Fatal(err)
	}

	var taskIDs [4]string
	var waitIDs [4]string
	for i := 0; i < 4; i++ {
		callID := fmt.Sprintf("call-img-%d", i+1)
		resp, err := svc.HandleTool(ctx, testFence(runID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1,
			RunID:           runID,
			CallID:          callID,
			Name:            "generate_image",
			Arguments:       json.RawMessage(fmt.Sprintf(`{"prompt":"并列套图第 %d 张","sourceNodeIds":[]}`, i+1)),
		})
		if err != nil {
			t.Fatalf("HandleTool %s failed: %v", callID, err)
		}
		if !resp.Terminate || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingMedia {
			t.Fatalf("call %s expected waiting_media with terminate=true, got %+v", callID, resp)
		}
		taskIDs[i] = stringValue(resp.Details["taskId"])
		waitIDs[i] = stringValue(resp.Details["waitingCallId"])
		if taskIDs[i] == "" || waitIDs[i] == "" {
			t.Fatalf("call %s missing taskId/waitingCallId: %+v", callID, resp.Details)
		}
	}

	// 验证队首活跃 waiting_call_id 未被第 2/3/4 次调用覆盖，且 ActiveTaskIDs 包含全部 4 个任务。
	runBeforePark, found, err := svc.store.GetRun(ctx, runID)
	if err != nil || !found {
		t.Fatalf("get run before park: %v", err)
	}
	if runBeforePark.WaitingCallID != waitIDs[0] {
		t.Fatalf("expected head waiting_call_id=%s preserved, got %s", waitIDs[0], runBeforePark.WaitingCallID)
	}
	stBeforePark, err := parseRunState(runBeforePark.StateJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(stBeforePark.ActiveTaskIDs) != 4 {
		t.Fatalf("expected 4 ActiveTaskIDs tracked, got %v", stBeforePark.ActiveTaskIDs)
	}

	// 模拟竞态场景：在 Pi 尚未完成 completeRun 停驻前，第 4 个任务已因 429 极速失败；
	// 随后 Pi 退出进入 completeRun，必须停驻在 waiting_media 而绝不关闭前序在途任务！
	media.setFailed(taskIDs[3], "429 Too Many Requests")
	svc.NotifyTaskDone(taskIDs[3])
	waitCondition(t, 3*time.Second, "第 4 张图快速失败收敛为 ready", func() bool {
		w4, ok, _ := svc.store.GetWaitingCallByID(ctx, waitIDs[3])
		return ok && w4 != nil && w4.Status == agentdto.WaitingCallStatusReady
	})

	if err := svc.completeRun(runID, "owner-1", 1); err != nil {
		t.Fatalf("completeRun with active sibling waits failed: %v", err)
	}
	parkedRun, _, err := svc.store.GetRun(ctx, runID)
	if err != nil || parkedRun.Status != agentdto.RunStatusWaitingMedia || parkedRun.WaitingCallID != waitIDs[0] {
		t.Fatalf("expected parked in waiting_media pointing to head %s, got status=%s ptr=%s",
			waitIDs[0], parkedRun.Status, parkedRun.WaitingCallID)
	}

	// 第 3 张图也因 429 快速失败：此时第 1、2 张仍在生图，Run 必须继续保持 waiting_media，绝不提前唤醒为 queued！
	media.setFailed(taskIDs[2], "429 rate limit exceeded")
	svc.NotifyTaskDone(taskIDs[2])
	waitCondition(t, 3*time.Second, "第 3 张图快速失败收敛为 ready", func() bool {
		w3, ok, _ := svc.store.GetWaitingCallByID(ctx, waitIDs[2])
		return ok && w3 != nil && w3.Status == agentdto.WaitingCallStatusReady
	})
	midRun, _, err := svc.store.GetRun(ctx, runID)
	if err != nil || midRun.Status != agentdto.RunStatusWaitingMedia {
		t.Fatalf("barrier violated! Run woke early while img 1 & 2 still running: status=%s", midRun.Status)
	}

	// 第 1 张图（队首）生图成功：此时第 2 张图仍在生图，waiting_call_id 应自动推进至 waitIDs[1]，Run 仍保持 waiting_media！
	media.setSucceeded(taskIDs[0], "res-key-img-1")
	svc.NotifyTaskDone(taskIDs[0])
	waitCondition(t, 3*time.Second, "第 1 张图成功且指针推进至第 2 张图", func() bool {
		r, ok, _ := svc.store.GetRun(ctx, runID)
		return ok && r != nil && r.WaitingCallID == waitIDs[1]
	})
	afterFirstRun, _, err := svc.store.GetRun(ctx, runID)
	if err != nil || afterFirstRun.Status != agentdto.RunStatusWaitingMedia {
		t.Fatalf("barrier violated after img 1 finished! img 2 still waiting, got status=%s", afterFirstRun.Status)
	}

	// 第 2 张图（最后一张在途图）生图成功：屏障全部满足，Run 正式推进为 queued！
	media.setSucceeded(taskIDs[1], "res-key-img-2")
	svc.NotifyTaskDone(taskIDs[1])
	waitCondition(t, 3*time.Second, "全部 4 张图落定后 Run 转入 queued", func() bool {
		r, ok, _ := svc.store.GetRun(ctx, runID)
		return ok && r != nil && r.Status == agentdto.RunStatusQueued
	})

	// 校验全程 0 条 tool_deferred(cancelled) 事件，且 2 条 tool_completed + 2 条 tool_failed 均真实落盘。
	events, err := svc.store.ListEventsAfter(ctx, runID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	var completedEvents, failedEvents, deferredEvents int
	for _, ev := range events {
		switch ev.Kind {
		case agentdto.EventToolCompleted:
			completedEvents++
		case agentdto.EventToolFailed:
			failedEvents++
		case agentdto.EventToolDeferred:
			deferredEvents++
		}
	}
	if deferredEvents != 0 || completedEvents != 2 || failedEvents != 2 {
		t.Fatalf("unexpected tool events: completed=%d failed=%d deferred=%d", completedEvents, failedEvents, deferredEvents)
	}

	// 验证唤醒恢复一次性领取全部 4 条 ready 回执并组装进单个合并 ResumeRequest，随后消费并在 completeRun 统一标为 resumed。
	readyBatch, err := svc.store.ListUnconsumedReadyWaitingCallsForRun(ctx, runID)
	if err != nil || len(readyBatch) != 4 {
		t.Fatalf("expected 4 unconsumed ready waiting calls, got %d err=%v", len(readyBatch), err)
	}
	resumeReq, err := multiWaitingResumeRequest(readyBatch, 2)
	if err != nil || resumeReq == nil {
		t.Fatalf("build multiWaitingResumeRequest failed: %v", err)
	}
	for i := 0; i < 4; i++ {
		callID := fmt.Sprintf("call-img-%d", i+1)
		if !strings.Contains(resumeReq.Content, callID) || !strings.Contains(resumeReq.Content, readyBatch[i].StageKey()) {
			t.Fatalf("resume content missing %s or its stageKey: %s", callID, resumeReq.Content)
		}
	}
	if resumeReq.Details["batchCount"] != 4 {
		t.Fatalf("expected batchCount=4, got %+v", resumeReq.Details)
	}

	// 模拟新租约 (epoch=2) 抢占、领取、注入快照、模型步确认消费并 completeRun 收尾。
	now := time.Now().UTC()
	claimedRun, ok, err := svc.store.ClaimRunLease(ctx, runID, "owner-2", now, time.Minute, agentdto.RunStatusRunning)
	if err != nil || !ok || claimedRun == nil {
		t.Fatalf("claim lease for resume: ok=%v err=%v", ok, err)
	}
	epoch := claimedRun.LeaseEpoch
	for i := range readyBatch {
		if ok, err := svc.store.ClaimWaitingCallResume(ctx, readyBatch[i].ID, readyBatch[i].FormID, readyBatch[i].FormVersion, epoch, now); err != nil || !ok {
			t.Fatalf("claim waiting %d failed: ok=%v err=%v", i, ok, err)
		}
	}
	if _, err := svc.withFencedRunTx(ctx, runID, "owner-2", epoch, func(_ *repository.Store, _ *agentdto.AgentRun, _ func(string, any) error) (map[string]any, error) {
		return map[string]any{"waiting_call_id": readyBatch[0].ID, "resume_waiting_call_id": readyBatch[0].ID, "resume_epoch": epoch}, nil
	}); err != nil {
		t.Fatal(err)
	}
	resumeFence := agentdto.RunLeaseFence{RunID: runID, LeaseOwner: "owner-2", LeaseEpoch: epoch}
	snapLine := fmt.Sprintf(`{"type":"session","version":3,"id":"s1"}`+"\n"+`{"type":"custom_message","id":"m1","parentId":null,"customType":"waiting_call_result","content":%q,"details":{"stageKey":%q}}`,
		resumeReq.Content, stringValue(resumeReq.Details["stageKey"]))
	if err := svc.saveSessionSnapshot(ctx, resumeFence, snapLine); err != nil {
		t.Fatalf("saveSessionSnapshot with multi stageKey failed: %v", err)
	}
	reloadedRun, reloadedState, err := svc.loadActiveRunFenced(ctx, resumeFence)
	if err != nil {
		t.Fatal(err)
	}
	rawMsg, _ := json.Marshal(map[string]any{"role": "user", "content": resumeReq.Content})
	if err := svc.consumeResumeWaitingIfNeeded(ctx, resumeFence, reloadedRun, reloadedState, []json.RawMessage{rawMsg}); err != nil {
		t.Fatalf("consumeResumeWaitingIfNeeded failed: %v", err)
	}
	if err := svc.completeRun(runID, "owner-2", epoch); err != nil {
		t.Fatalf("final completeRun failed: %v", err)
	}

	allFinalWaits, err := svc.store.ListWaitingCallsForRun(ctx, runID)
	if err != nil || len(allFinalWaits) != 4 {
		t.Fatalf("list final waiting calls: len=%d err=%v", len(allFinalWaits), err)
	}
	for _, w := range allFinalWaits {
		if w.Status != agentdto.WaitingCallStatusResumed || w.ConsumedAt == nil {
			t.Fatalf("expected all 4 waiting calls marked resumed & consumed, got id=%s status=%s consumed=%v", w.ID, w.Status, w.ConsumedAt)
		}
	}
}

// TestPresentChoicesAndSetAgentState_APIModeAutoAlignWorkVersion 验证：
// API 模式下（持有有效 RunLeaseFence）同一会话连续多轮不传 workVersion 调用 set_agent_state(steps) 与 present_choices 均自动对齐成功，
// 同时保留 waiting_input 未决表单互斥、ConfirmationFingerprint 已答确认点防重复询问，以及 workPrompt 输出可读 workVersion。
func TestPresentChoicesAndSetAgentState_APIModeAutoAlignWorkVersion(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := t.Context()

	// 第 1 轮 Run：不传 workVersion 先设 steps，再调 present_choices 发起表单 1。
	insertActiveRun(t, svc, nil)
	fence1 := testFence(testRunID)

	stepResp1, err := svc.HandleTool(ctx, fence1, agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           testRunID,
		CallID:          "call-steps-1",
		Name:            "set_agent_state",
		Arguments:       json.RawMessage(`{"phase":"concept","steps":[{"id":"s1","title":"规划主图","stage":"advice"}]}`),
	})
	if err != nil || stepResp1.IsError {
		t.Fatalf("round 1 set_agent_state without workVersion failed: resp=%+v err=%v", stepResp1, err)
	}

	choiceResp1, err := svc.HandleTool(ctx, fence1, agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           testRunID,
		CallID:          "call-choices-1",
		Name:            "present_choices",
		Arguments:       json.RawMessage(`{"fields":[{"id":"tone","label":"视觉调性","kind":"single","options":["极简白底","质感暗调"]}]}`),
	})
	if err != nil || choiceResp1.IsError || !choiceResp1.Terminate {
		t.Fatalf("round 1 present_choices without workVersion failed: resp=%+v err=%v", choiceResp1, err)
	}

	if err := svc.completeRun(testRunID, fence1.LeaseOwner, fence1.LeaseEpoch); err != nil {
		t.Fatalf("park round 1 waiting_input failed: %v", err)
	}

	// 验证 workPrompt 包含清晰可读的 workVersion 信息。
	run1, _, _ := svc.store.GetRun(ctx, testRunID)
	wp, err := svc.workPrompt(ctx, run1)
	if err != nil || !strings.Contains(wp, "workVersion=2") {
		t.Fatalf("expected workPrompt to contain readable workVersion=2, got: %s (err=%v)", wp, err)
	}

	// 未决表单互斥校验：当表单 1 仍处于 waiting_input 未回答时，即使自动对齐版本也必须拒绝并发起第二个未决表单。
	run2ID := "run-choices-round-2"
	insertE2EActiveRun(t, svc, run2ID, "c1")
	fence2 := testFence(run2ID)
	dupPendingResp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           run2ID,
		CallID:          "call-while-pending",
		Name:            "present_choices",
		Arguments:       json.RawMessage(`{"fields":[{"id":"ratio","label":"画幅比例","kind":"single","options":["1:1","3:4"]}]}`),
	})
	if err != nil || !dupPendingResp.IsError {
		t.Fatalf("expected conflict while previous form is still waiting_input, got resp=%+v err=%v", dupPendingResp, err)
	}

	// 用户回答第 1 轮表单（推进服务端 workVersion 至 3）。
	workSnap, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	if err != nil || workSnap.Form == nil {
		t.Fatalf("read work before answer: snap=%+v err=%v", workSnap, err)
	}
	svc.closed.Store(true)
	_, err = svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project:       "p1",
		Conversation:  "c1",
		Version:       workSnap.Version,
		WaitingCallID: stringValue(choiceResp1.Details["waitingCallId"]),
		FormID:        workSnap.Form.ID,
		FormVersion:   workSnap.Form.Version,
		Answers:       map[string]json.RawMessage{"tone": json.RawMessage(`"极简白底"`)},
	}, "answer")
	if err != nil {
		t.Fatalf("answer round 1 form failed: %v", err)
	}

	// 已答确认点防重复询问校验：同一字段指纹再次询问必须返回 confirmation_already_answered。
	repeatSameFp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           run2ID,
		CallID:          "call-repeat-fp",
		Name:            "present_choices",
		Arguments:       json.RawMessage(`{"fields":[{"id":"tone","label":"视觉调性","kind":"single","options":["极简白底","质感暗调"]}]}`),
	})
	if err != nil || !repeatSameFp.IsError || repeatSameFp.Details["code"] != "confirmation_already_answered" {
		t.Fatalf("expected confirmation_already_answered for identical answered fields, got %+v err=%v", repeatSameFp, err)
	}

	// 验证 get_canvas_summary（API 与外部 Codex 查询）与无 steps 的 set_agent_state 均回传显式 workVersion。
	sumResp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: run2ID, CallID: "call-sum-wv", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`),
	})
	if err != nil || sumResp.IsError || fmt.Sprint(sumResp.Details["workVersion"]) != "3" {
		t.Fatalf("expected API get_canvas_summary workVersion=3, got %+v err=%v", sumResp, err)
	}
	extSum, err := svc.QueryPlatformTool(ctx, "u1", agentdto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "codex-exec-1", CallID: "codex-sum-1", Name: "get_canvas_summary",
	})
	if err != nil || fmt.Sprint(extSum["workVersion"]) != "3" {
		t.Fatalf("expected external get_canvas_summary workVersion=3, got %+v err=%v", extSum, err)
	}
	plainStateResp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: run2ID, CallID: "call-plain-state", Name: "set_agent_state", Arguments: json.RawMessage(`{"phase":"storyboard"}`),
	})
	if err != nil || plainStateResp.IsError || fmt.Sprint(plainStateResp.Details["workVersion"]) != "3" {
		t.Fatalf("expected plain set_agent_state workVersion=3, got %+v err=%v", plainStateResp, err)
	}

	// 第 2 轮不传 workVersion 先修订追加 steps，再调用 present_choices 询问全新确认点，两者均应成功！
	stepResp2, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           run2ID,
		CallID:          "call-steps-2",
		Name:            "set_agent_state",
		Arguments:       json.RawMessage(`{"phase":"storyboard","steps":[{"id":"s1","title":"规划主图（已定调）","stage":"advice"},{"id":"s2","title":"批量出图","stage":"advice"}]}`),
	})
	if err != nil || stepResp2.IsError {
		t.Fatalf("round 2 set_agent_state without workVersion failed: resp=%+v err=%v", stepResp2, err)
	}

	choiceResp2, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           run2ID,
		CallID:          "call-choices-2",
		Name:            "present_choices",
		Arguments:       json.RawMessage(`{"fields":[{"id":"ratio","label":"画幅比例","kind":"single","options":["1:1","3:4"]}]}`),
	})
	if err != nil || choiceResp2.IsError || !choiceResp2.Terminate {
		t.Fatalf("round 2 present_choices without workVersion failed: resp=%+v err=%v", choiceResp2, err)
	}
}

// TestGenerateMediaBatch_DirectCreateNodesAutoGroupAnd429ExponentialBackoffRetry 验证：
//  1. 无预置空占位 nodeId 时直接传 items(title/prompt/sourceNodeIds/size) + groupTitle，默认并发为 2；
//  2. request_approval 预览阶段绝不向画布写脏节点，批准进入 activateMediaBatch 后一次性创建防重叠节点、入边、generationSpec(prompt-only) 与 Group 编组；
//  3. 某条子任务首次遇上游明确未建单 429 限流（taskFacts.canRetry=true）时，自动置回 pending + NextRetryAt 指数退避，
//     受控 Timer 到期后在同一 nodeId 上以 Attempts=2 新确定性 clientTaskID 自动重提并最终成功。
func TestGenerateMediaBatch_DirectCreateNodesAutoGroupAnd429ExponentialBackoffRetry(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	canvas := newFakeCanvas()
	canvas.mu.Lock()
	canvas.project.Nodes = []map[string]any{
		{
			"id":       "prod-anchor-1",
			"type":     "image",
			"title":    "商品参考图",
			"position": map[string]any{"x": 100.0, "y": 120.0},
			"width":    320.0,
			"height":   320.0,
			"metadata": map[string]any{
				"status":     "success",
				"storageKey": "resource:prod-1",
				"content":    "/api/resources/prod-1/file",
				"mimeType":   "image/png",
			},
		},
	}
	canvas.project.Connections = []map[string]any{}
	canvas.mu.Unlock()

	media := newAsyncMediaStub(db)
	var submittedClientKeys []string
	media.onCreateSubmit = func(req agentdto.MediaTaskRequest, _ string) {
		media.mu.Lock()
		submittedClientKeys = append(submittedClientKeys, req.ClientTaskID)
		media.mu.Unlock()
	}

	svc := newAsyncTestServiceOnDB(t, db, canvas, media)
	svc.closed.Store(true)

	runID := "run-batch-direct-create"
	insertE2EActiveRun(t, svc, runID, "conv-batch-create")

	argsJSON := `{
		"mode": "image",
		"groupTitle": "淘宝主图套图 · 3张",
		"items": [
			{"title": "主图01｜白底首图", "prompt": "极简纯白底商品正视图", "sourceNodeIds": ["prod-anchor-1"], "size": "1:1"},
			{"title": "主图02｜场景展示", "prompt": "自然阳光木桌场景展示图", "sourceNodeIds": ["prod-anchor-1"], "size": "1:1"},
			{"title": "主图03｜卖点特写", "prompt": "微距材质纹理细节特写图", "sourceNodeIds": ["prod-anchor-1"], "size": "3:4"}
		]
	}`

	// 1. 默认 request_approval 模式调用：应返回 waiting_approval，且画布在批准前保持零脏写（仅原有 1 个参考节点）！
	resp, err := svc.HandleTool(ctx, testFence(runID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1,
		RunID:           runID,
		CallID:          "call-batch-direct",
		Name:            "generate_media_batch",
		Arguments:       json.RawMessage(argsJSON),
	})
	if err != nil {
		t.Fatalf("HandleTool generate_media_batch failed: %v", err)
	}
	if !resp.Terminate || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("expected waiting_approval, got %+v", resp)
	}
	batchID := stringValue(resp.Details["batchId"])
	approvalID := stringValue(resp.Details["approvalId"])

	batchBeforeApprove, found, err := svc.store.GetMediaBatch(ctx, batchID)
	if err != nil || !found || batchBeforeApprove == nil {
		t.Fatalf("load prepared batch: %v", err)
	}
	if batchBeforeApprove.Concurrency != 2 || mediabatch.DefaultConcurrency != 2 {
		t.Fatalf("expected default concurrency=2, got %d", batchBeforeApprove.Concurrency)
	}
	snapBeforeApprove, _ := canvas.GetProject(ctx, "u1", "p1")
	if len(snapBeforeApprove.Nodes) != 1 {
		t.Fatalf("preview stage must be zero dirty canvas writes! expected 1 node before approval, got %d", len(snapBeforeApprove.Nodes))
	}

	if err := svc.completeRun(runID, "owner-1", 1); err != nil {
		t.Fatalf("park waiting_approval failed: %v", err)
	}

	// 2. 用户批准批量审批卡：触发 activateMediaBatch 一次性新建 3 个防重叠占位节点 + 3 条连线 + 1 个 Group 编组容器。
	cards, err := svc.ListActions(ctx, "u1", "p1", "conv-batch-create")
	if err != nil || len(cards) != 1 || cards[0].Approval.ID != approvalID {
		t.Fatalf("expected 1 pending batch action card, got %+v err=%v", cards, err)
	}
	if _, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID:     approvalID,
		ProjectID:      "p1",
		ConversationID: "conv-batch-create",
		Version:        cards[0].Intent.Version,
		Digest:         cards[0].Intent.Digest,
		Decision:       "approved",
		Key:            "approve-direct-batch",
	}); err != nil {
		t.Fatalf("approve direct batch failed: %v", err)
	}

	// 幂等重入校验：再次调用 MaterializeOnActivate 不应重复创建任何节点或编组。
	activeBatch, _, _ := svc.store.GetMediaBatch(ctx, batchID)
	if dupChanged, matErr := svc.mediaBatch.MaterializeOnActivate(ctx, activeBatch); matErr != nil || dupChanged != nil {
		t.Fatalf("MaterializeOnActivate must be idempotent on re-entry, got changed=%+v err=%v", dupChanged, matErr)
	}

	snapAfterApprove, _ := canvas.GetProject(ctx, "u1", "p1")
	// 1 原参考图 + 3 新建图片节点 + 1 Group 编组节点 = 5 个节点；3 条入边连线。
	if len(snapAfterApprove.Nodes) != 5 {
		t.Fatalf("expected 5 canvas nodes (1 ref + 3 batch images + 1 group), got %d", len(snapAfterApprove.Nodes))
	}
	if len(snapAfterApprove.Connections) != 3 {
		t.Fatalf("expected 3 connections from prod-anchor-1 to batch nodes, got %d", len(snapAfterApprove.Connections))
	}
	var groupNodeID string
	createdBatchNodes := 0
	positions := map[string]bool{}
	for _, n := range snapAfterApprove.Nodes {
		nType := stringValue(n["type"])
		nID := stringValue(n["id"])
		if nType == "group" {
			groupNodeID = nID
			if stringValue(n["title"]) != "淘宝主图套图 · 3张" {
				t.Fatalf("unexpected group title: %v", n["title"])
			}
		} else if strings.HasPrefix(nID, "image-batch-") {
			createdBatchNodes++
			pos, _ := n["position"].(map[string]any)
			posKey := fmt.Sprintf("%.1f,%.1f", pos["x"], pos["y"])
			if positions[posKey] {
				t.Fatalf("batch nodes overlapped at position %s", posKey)
			}
			positions[posKey] = true
			meta, _ := n["metadata"].(map[string]any)
			spec, _ := meta["generationSpec"].(map[string]any)
			if stringValue(spec["textInputMode"]) != "prompt-only" {
				t.Fatalf("expected generationSpec.textInputMode=prompt-only on %s, got %+v", nID, spec)
			}
		}
	}
	if groupNodeID == "" || createdBatchNodes != 3 {
		t.Fatalf("expected group node and 3 image-batch-* nodes, got group=%q count=%d", groupNodeID, createdBatchNodes)
	}
	for _, n := range snapAfterApprove.Nodes {
		if strings.HasPrefix(stringValue(n["id"]), "image-batch-") {
			meta, _ := n["metadata"].(map[string]any)
			if stringValue(meta["groupId"]) != groupNodeID {
				t.Fatalf("expected batch node %s metadata.groupId=%s, got %v", stringValue(n["id"]), groupNodeID, meta["groupId"])
			}
		}
	}

	// 3. 默认并发=2：等待前 2 条提交成功（index 0 与 index 1），第 3 条保持 pending 排队。
	waitCondition(t, 4*time.Second, "并发槽 2 先提交前 2 条任务", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok || b == nil {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		return len(its) == 3 &&
			its[0].Status == agentdto.MediaBatchItemSubmitted &&
			its[1].Status == agentdto.MediaBatchItemSubmitted &&
			its[2].Status == agentdto.MediaBatchItemPending
	})

	bRunning, _, _ := svc.store.GetMediaBatch(ctx, batchID)
	runningItems, _ := mediabatch.DecodeItems(bRunning.ItemsJSON)
	item0Task1 := runningItems[0].TaskID
	item1Task1 := runningItems[1].TaskID
	item1OrigNodeID := runningItems[1].NodeID

	// 让第 1 条成功释放 1 个并发槽，同时让第 2 条遇到明确未建单 429 限流失败（taskFacts.canRetry=true）！
	media.setSucceeded(item0Task1, "res-batch-0")
	svc.NotifyTaskDone(item0Task1)

	media.mu.Lock()
	media.tasks[item1Task1] = &agentdto.MediaTaskResult{
		TaskID:    item1Task1,
		Status:    "failed",
		ErrorCode: "rate_limited",
		Error:     "429 Too Many Requests: upstream rate limit",
		TaskFacts: map[string]any{
			"canRetry":          true,
			"taskSubmitted":     false,
			"submissionOutcome": "rejected",
		},
	}
	media.mu.Unlock()
	svc.NotifyTaskDone(item1Task1)

	// 验证第 2 条自动置回 pending + NextRetryAt（指数退避 ~2500ms），且第 3 条拿到空闲并发槽已提交。
	waitCondition(t, 3*time.Second, "第 2 条遇 429 置回 pending+NextRetryAt 且第 3 条提交", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok || b == nil {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		return len(its) == 3 &&
			its[0].Status == agentdto.MediaBatchItemSucceeded &&
			its[1].Status == agentdto.MediaBatchItemPending &&
			its[1].NextRetryAt != nil &&
			its[1].RetryCount == 1 &&
			its[2].Status == agentdto.MediaBatchItemSubmitted
	})

	// 完成第 3 条任务，并等待受控 Timer 在 ~2.5s 退避到期后自动在同一 nodeId 上以 Attempts=2 重提第 2 条任务！
	bMid, _, _ := svc.store.GetMediaBatch(ctx, batchID)
	midItems, _ := mediabatch.DecodeItems(bMid.ItemsJSON)
	media.setSucceeded(midItems[2].TaskID, "res-batch-2")
	svc.NotifyTaskDone(midItems[2].TaskID)

	var item1RetryTaskID string
	waitCondition(t, 6*time.Second, "第 2 条退避到期后以 Attempts=2 在同一 nodeId 自动重提", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok || b == nil {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		if len(its) == 3 && its[1].Attempts == 2 && its[1].Status == agentdto.MediaBatchItemSubmitted && its[1].TaskID != "" && its[1].TaskID != item1Task1 {
			item1RetryTaskID = its[1].TaskID
			return its[1].NodeID == item1OrigNodeID && its[1].ClientTaskID == fmt.Sprintf("batch:%s:1:2", batchID)
		}
		return false
	})

	// 让重提后的第 2 条任务成功，验证整批落 done 且 Run 被唤醒为 queued！
	media.setSucceeded(item1RetryTaskID, "res-batch-1-retried")
	svc.NotifyTaskDone(item1RetryTaskID)

	waitCondition(t, 4*time.Second, "整批 3 张全部成功落 done 并唤醒 Run 至 queued", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		r, rOk, _ := svc.store.GetRun(ctx, runID)
		return ok && b != nil && b.Phase == agentdto.MediaBatchPhaseDone &&
			rOk && r != nil && r.Status == agentdto.RunStatusQueued
	})

	finalBatch, _, _ := svc.store.GetMediaBatch(ctx, batchID)
	finalItems, _ := mediabatch.DecodeItems(finalBatch.ItemsJSON)
	for i, it := range finalItems {
		if it.Status != agentdto.MediaBatchItemSucceeded {
			t.Fatalf("item %d expected succeeded, got %+v", i, it)
		}
	}
	if finalItems[1].Attempts != 2 || finalItems[1].NodeID != item1OrigNodeID {
		t.Fatalf("expected item 1 retried on same node %s with attempts=2, got %+v", item1OrigNodeID, finalItems[1])
	}
}
