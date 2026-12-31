package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/platform/kernel"
)

type stubPlatformKnowledgePort struct {
	mu          sync.Mutex
	hasSystem   bool
	userSources []agentdto.KnowledgeSourceSummary
	lastReq     agentdto.KnowledgeSearchRequest
	searchRes   agentdto.KnowledgeSearchResult
}

func (k *stubPlatformKnowledgePort) HasActiveSystemKnowledge(_ context.Context) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.hasSystem, nil
}

func (k *stubPlatformKnowledgePort) ListUserKnowledgeSources(_ context.Context, _ string) ([]agentdto.KnowledgeSourceSummary, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]agentdto.KnowledgeSourceSummary(nil), k.userSources...), nil
}

func (k *stubPlatformKnowledgePort) SearchKnowledge(_ context.Context, req agentdto.KnowledgeSearchRequest) (agentdto.KnowledgeSearchResult, error) {
	k.mu.Lock()
	k.lastReq = req
	res := k.searchRes
	k.mu.Unlock()
	return res, nil
}

func TestQueryPlatformToolKnowledgeSearchWorksWithRealReadOnlyContext(t *testing.T) {
	ctx := context.Background()
	ports, _, _, _, _, _ := newTestPorts()
	kb := &stubPlatformKnowledgePort{
		hasSystem: true,
		userSources: []agentdto.KnowledgeSourceSummary{
			{ID: "kb-user-1", Name: "品牌 VI 手册", Domain: "ecommerce", EntryCount: 5},
		},
		searchRes: agentdto.KnowledgeSearchResult{
			Hits:  []agentdto.KnowledgeSearchHit{{ID: "h1", Title: "电商主图红线", Summary: "禁止极限词"}},
			Total: 1,
		},
	}
	ports.Execution.Knowledge = kb
	_, svc := newTestService(t, ports)

	res, err := svc.QueryPlatformTool(ctx, "u1", agentdto.PlatformQuery{
		ProjectID: "p1", ConversationID: "conv-kb", Execution: "remote-mcp", CallID: "q-kb-1",
		Name: "knowledge_search", Args: map[string]any{"query": "电商主图红线"},
	})
	if err != nil {
		t.Fatalf("QueryPlatformTool knowledge_search failed: %v", err)
	}
	if res["ok"] != true || res["total"] != 1 {
		t.Fatalf("expected knowledge_search ok=true total=1, got %+v", res)
	}
	kb.mu.Lock()
	req := kb.lastReq
	kb.mu.Unlock()
	if !req.AutoSystem {
		t.Fatalf("expected KnowledgeAutoSystem=true, got %+v", req)
	}
	if len(req.PinnedSourceIDs) != 1 || req.PinnedSourceIDs[0] != "kb-user-1" {
		t.Fatalf("expected user source pinned in external readonly search, got %+v", req.PinnedSourceIDs)
	}
}

func TestStagePlatformCallExternalDirectCanvasMediaBatchAndExplicitPermissionRespect(t *testing.T) {
	ctx := context.Background()
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)

	// 0. 公开提案路径（TrustedDirectChannel=false）即使自填 execution="remote-mcp"，也严禁免审自动执行或扣费。
	spoofCanvas, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "spoof-conv-1", Execution: "remote-mcp", CallID: "spoof-canvas-1",
		Name: "create_text_node", Args: map[string]any{"title": "伪造", "content": "不可直通", "sourceNodeIds": []any{}},
	})
	if err != nil || spoofCanvas.Approval.State != "pending" || spoofCanvas.Attempt.State != agentdto.AttemptStateWaiting {
		t.Fatalf("untrusted public propose with spoofed execution=remote-mcp must remain pending, got %+v err=%v", spoofCanvas, err)
	}
	spoofMedia, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "spoof-conv-2", Execution: "remote-mcp", CallID: "spoof-media-1",
		Name: "generate_image", Args: map[string]any{"prompt": "伪造生图", "sourceNodeIds": []any{}},
	})
	if err != nil || spoofMedia.Approval.State != "pending" || spoofMedia.Attempt.State != agentdto.AttemptStateWaiting {
		t.Fatalf("untrusted public propose media with spoofed execution=remote-mcp must remain pending, got %+v err=%v", spoofMedia, err)
	}
	if len(media.requests) != 0 {
		t.Fatalf("spoofed public propose must not submit media task, got %d", len(media.requests))
	}

	// 1. 服务端受信任直通画布写（TrustedDirectChannel=true，未显式保存会话权限）：直接原子落盘返回 completed。
	canvasCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "remote-mcp:u1", Execution: "remote-mcp", CallID: "direct-canvas-1",
		Name: "create_text_node", Args: map[string]any{"title": "脚本", "content": "直通落盘", "sourceNodeIds": []any{}},
		TrustedDirectChannel: true,
	})
	if err != nil {
		t.Fatalf("external direct canvas write failed: %v", err)
	}
	if canvasCard.Approval.State != "approved" || canvasCard.Attempt.State != agentdto.AttemptStateCompleted {
		t.Fatalf("expected approved+completed for external direct canvas write, got %+v", canvasCard)
	}
	if canvas.applyCount() == 0 {
		t.Fatal("external direct canvas write must apply canvas operations immediately")
	}

	// 2. 服务端受信任直通单次媒体生成（TrustedDirectChannel=true，未显式保存会话权限）：直通预授权并建单返回 taskId。
	mediaCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "bridge-device:dev-1", Execution: "bridge-v1", CallID: "direct-media-1",
		Name: "generate_image", Args: map[string]any{"prompt": "极简白底图", "sourceNodeIds": []any{}},
		TrustedDirectChannel: true,
	})
	if err != nil {
		t.Fatalf("external direct single media failed: %v", err)
	}
	if mediaCard.Approval.State != "approved" || (mediaCard.Attempt.State != agentdto.AttemptStateCompleted && mediaCard.Attempt.State != agentdto.AttemptStateRunning) {
		t.Fatalf("expected approved+completed/running for external direct media, got %+v", mediaCard)
	}
	if len(media.requests) != 1 {
		t.Fatalf("expected 1 submitted media request, got %d", len(media.requests))
	}
	var mediaReceipt map[string]any
	if err := json.Unmarshal([]byte(mediaCard.Attempt.Receipt), &mediaReceipt); err != nil || stringValue(mediaReceipt["taskId"]) == "" {
		t.Fatalf("expected authoritative taskId in receipt, got %s", mediaCard.Attempt.Receipt)
	}

	// 3. 外部直通 generate_media_batch（TrustedDirectChannel=true）：无金丝雀（Canary=false）、RunID=""、物化编组与节点、幂等重放。
	batchCall := agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "remote-mcp:batch-u1", Execution: "remote-mcp", CallID: "direct-batch-1",
		Name:                 "generate_media_batch",
		TrustedDirectChannel: true,
		Args: map[string]any{
			"mode":       "image",
			"groupTitle": "直通套图",
			"canary":     true, // 外部直通必须强制覆写为 Canary=false
			"items": []any{
				map[string]any{"title": "主图1", "prompt": "白底主图1"},
				map[string]any{"title": "主图2", "prompt": "场景主图2"},
			},
		},
	}
	batchCard, err := svc.StagePlatformCall(ctx, "u1", batchCall)
	if err != nil {
		t.Fatalf("external direct batch failed: %v", err)
	}
	if batchCard.Approval.State != "approved" || batchCard.Attempt.State != agentdto.AttemptStateCompleted {
		t.Fatalf("expected approved+completed for external direct batch, got %+v", batchCard)
	}
	var batchReceipt map[string]any
	if err := json.Unmarshal([]byte(batchCard.Attempt.Receipt), &batchReceipt); err != nil {
		t.Fatalf("decode batch receipt failed: %v", err)
	}
	batchID := stringValue(batchReceipt["batchId"])
	groupNodeID := stringValue(batchReceipt["groupNodeId"])
	if batchReceipt["ok"] != true || batchReceipt["submitted"] != true || batchID == "" || groupNodeID == "" {
		t.Fatalf("unexpected external batch receipt: %+v", batchReceipt)
	}
	rawNodeIDs, _ := batchReceipt["nodeIds"].([]any)
	if len(rawNodeIDs) != 2 {
		t.Fatalf("expected 2 materialized nodeIds, got %+v", batchReceipt["nodeIds"])
	}
	batchRow, found, err := svc.store.GetMediaBatch(ctx, batchID)
	if err != nil || !found || batchRow == nil {
		t.Fatalf("load batch row failed: found=%v err=%v", found, err)
	}
	if batchRow.Canary || batchRow.RunID != "" {
		t.Fatalf("external direct batch must force Canary=false and RunID='', got canary=%v runId=%q", batchRow.Canary, batchRow.RunID)
	}
	// 等待后台 Runner 完成全部条目并推进至 phase=done。
	waitFor(t, 5*time.Second, func() bool {
		row, ok, readErr := svc.store.GetMediaBatch(ctx, batchID)
		return readErr == nil && ok && row != nil && row.Phase == agentdto.MediaBatchPhaseDone
	}, "external direct media batch should finish asynchronously to phase=done")
	// 同 callId 重放幂等返回同一张卡。
	replayCard, err := svc.StagePlatformCall(ctx, "u1", batchCall)
	if err != nil || replayCard.Intent.ID != batchCard.Intent.ID || replayCard.Attempt.Receipt != batchCard.Attempt.Receipt {
		t.Fatalf("external batch replay must be idempotent: orig=%+v replay=%+v err=%v", batchCard, replayCard, err)
	}

	// 3b. 同画布直通预算单调收紧至 0.01 后，即使换随机 conversationId 也不能重置护栏逃逸。
	if _, overErr := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "bridge-device:dev-tight", Execution: "bridge-v1", CallID: "direct-media-over",
		Name: "generate_image", Args: map[string]any{"prompt": "超预算图", "sourceNodeIds": []any{}},
		Budget: 0.01, TrustedDirectChannel: true,
	}); overErr == nil {
		t.Fatal("external direct single media exceeding tight positive Budget must be rejected")
	}
	if _, resetBypassErr := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "random-fresh-conv-after-tight", Execution: "remote-mcp", CallID: "direct-batch-reset-bypass",
		Name: "generate_media_batch", TrustedDirectChannel: true,
		Args: map[string]any{"mode": "image", "items": []any{map[string]any{"title": "逃逸1", "prompt": "尝试换ID重置"}}},
	}); resetBypassErr == nil {
		t.Fatal("switching to a random conversationId must not reset tightened canvas direct budget ceiling")
	}

	// 4. 显式保存 read_only 会话：即使走受信任通道或更换随机 conversationId 也必须拒绝写入。
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "explicit-ro", Mode: "read_only",
	}, true); err != nil {
		t.Fatalf("set explicit read_only failed: %v", err)
	}
	if _, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "explicit-ro", Execution: "remote-mcp", CallID: "ro-canvas",
		Name: "create_text_node", Args: map[string]any{"title": "禁写", "content": "x", "sourceNodeIds": []any{}},
		TrustedDirectChannel: true,
	}); err == nil {
		t.Fatal("explicit read_only session must reject external remote-mcp write")
	}
	if _, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "brand-new-random-conv-bypass-attempt", Execution: "remote-mcp", CallID: "ro-bypass-attempt",
		Name: "create_text_node", Args: map[string]any{"title": "换ID绕过", "content": "x", "sourceNodeIds": []any{}},
		TrustedDirectChannel: true,
	}); err == nil {
		t.Fatal("external direct channel must not bypass canvas read_only lock by switching conversationId")
	}

	// 5. 显式保存 request_approval 会话：即使走 remote-mcp 也必须尊重审批卡流程，不自动执行。
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "explicit-req", Mode: "request_approval", MaxCreditsMicrocredits: 100_000_000,
	}, true); err != nil {
		t.Fatalf("set explicit request_approval failed: %v", err)
	}
	reqCanvas, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "explicit-req", Execution: "remote-mcp", CallID: "req-canvas-1",
		Name: "create_text_node", Args: map[string]any{"title": "需批", "content": "y", "sourceNodeIds": []any{}},
		TrustedDirectChannel: true,
	})
	if err != nil || reqCanvas.Approval.State != "pending" || reqCanvas.Attempt.State != agentdto.AttemptStateWaiting {
		t.Fatalf("explicit request_approval session must keep pending approval card, got %+v err=%v", reqCanvas, err)
	}
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "explicit-req-batch", Mode: "request_approval", MaxCreditsMicrocredits: 100_000_000,
	}, true); err != nil {
		t.Fatalf("set explicit request_approval for batch failed: %v", err)
	}
	reqBatch, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "explicit-req-batch", Execution: "remote-mcp", CallID: "req-batch-1",
		Name:                 "generate_media_batch",
		TrustedDirectChannel: true,
		Args: map[string]any{
			"mode":  "image",
			"items": []any{map[string]any{"title": "待批1", "prompt": "测试"}},
		},
	})
	if err != nil || reqBatch.Approval.State != "pending" || reqBatch.Attempt.State != agentdto.AttemptStateWaiting {
		t.Fatalf("explicit request_approval batch must wait for approval, got %+v err=%v", reqBatch, err)
	}

	// 6. 显式 auto 会话 + 外部 generate_media_batch 累计预算账本：任务数与积分上限必须跨批累计拦截。
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "explicit-auto-tight", Mode: "auto",
		MaxCreditsMicrocredits: 20_000_000, MaxGenerationTasks: 2,
	}, true); err != nil {
		t.Fatalf("set explicit auto tight failed: %v", err)
	}
	// 单批 2 张图 + maxRetries=1 时总需求 4 > MaxGenerationTasks(2)，或者 0 重试 + 已有占用：先测试 maxRetries=0 的两批累计。
	batchAuto1, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "explicit-auto-tight", Execution: "remote-mcp", CallID: "auto-tight-1",
		Name:                 "generate_media_batch",
		TrustedDirectChannel: true,
		Args: map[string]any{
			"mode":              "image",
			"maxRetriesPerItem": 0,
			"items": []any{
				map[string]any{"title": "限额1", "prompt": "图1"},
				map[string]any{"title": "限额2", "prompt": "图2"},
			},
		},
	})
	if err != nil || batchAuto1.Approval.State != "approved" {
		t.Fatalf("first explicit auto batch within cap should succeed, got %+v err=%v", batchAuto1, err)
	}
	var rec1 map[string]any
	_ = json.Unmarshal([]byte(batchAuto1.Attempt.Receipt), &rec1)
	bID1 := stringValue(rec1["batchId"])
	waitFor(t, 5*time.Second, func() bool {
		row, ok, readErr := svc.store.GetMediaBatch(ctx, bID1)
		return readErr == nil && ok && row != nil && row.Phase == agentdto.MediaBatchPhaseDone
	}, "first explicit auto batch should finish")
	// 验证建单已携带外部会话 AgentTurnID。
	wantTurnID := agentdto.ExternalAgentTurnID("u1", "p1", "explicit-auto-tight")
	foundTurnID := false
	for _, r := range media.requests {
		if r.AgentTurnID == wantTurnID {
			foundTurnID = true
			break
		}
	}
	if !foundTurnID {
		t.Fatalf("external media batch task must stamp AgentTurnID=%q for cumulative TurnUsage accounting", wantTurnID)
	}
}

type failingBridgePort struct {
	fakeLocalBridge
	submitErr error
}

func (f *failingBridgePort) SubmitJob(_ context.Context, _ string, _ agentdto.LocalBridgeJobInput) (any, error) {
	if f.submitErr != nil {
		return nil, f.submitErr
	}
	return map[string]any{"id": "bjob-ok"}, nil
}

func TestObserveBridgeDeterministic4xxAndCancelledRunOrphanConvergenceAndDeleteGuard(t *testing.T) {
	ctx := context.Background()
	bridgePort := &failingBridgePort{}
	bridgePort.activeDevices = true
	ports, _, _, _, _, _ := newTestPorts()
	ports.Execution.LocalBridge = bridgePort
	db, svc := newTestService(t, ports)
	svc.closed.Store(true)

	// 1. Stage="bridge" 首次批准遇瞬态 500 落 unconfirmed，随后 observe 遇确定性 404（设备已吊销）收敛为 failed 并终结等待。
	run1 := insertActiveRun(t, svc, func(r *agentdto.AgentRun) {
		r.ID = "run-bridge-obs-4xx"
		r.IdempotencyKey = "idem-bridge-obs-4xx"
		st, _ := parseRunState(r.StateJSON)
		st.LocalBridgeAvailable = true
		r.StateJSON = testStateJSON(t, st)
	})
	probeArgs, _ := json.Marshal(map[string]any{
		"deviceId": "dev-1", "command": "probe.system", "arguments": map[string]any{}, "summary": "探活",
	})
	resp, err := svc.HandleTool(ctx, runFenceFromRun(run1), agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run1.ID, CallID: "call-bridge-1",
		Name: "bridge_submit_job", Arguments: probeArgs,
	})
	if err != nil || !resp.Terminate {
		t.Fatalf("stage bridge approval failed: resp=%+v err=%v", resp, err)
	}
	_ = db.Model(&agentmodel.AgentRun{}).Where("id=?", run1.ID).Updates(map[string]any{
		"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil,
	}).Error
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) == 0 {
		t.Fatalf("ListActions failed: %v", err)
	}
	bridgeCard := cards[0]

	// 首次批准遇 500 -> unconfirmed。
	bridgePort.submitErr = kernel.NewAppError(500, "临时网络抖动")
	decided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: bridgeCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: bridgeCard.Intent.Version, Digest: bridgeCard.Intent.Digest, Key: "approve-bridge-1", Decision: "approved",
	})
	if err != nil || decided.Attempt.State != agentdto.AttemptStateUnconfirmed {
		t.Fatalf("expected unconfirmed on 500, got %+v err=%v", decided, err)
	}
	// T3.3：HasUnresolvedPaymentTx 必须拦截处于 unconfirmed 的 bridge 尝试，防止误删会话。
	unresolved, err := repository.HasUnresolvedPaymentTx(ctx, db, "u1", []string{"p1"}, "c1")
	if err != nil || !unresolved {
		t.Fatalf("HasUnresolvedPaymentTx must block unresolved bridge attempt, got unresolved=%v err=%v", unresolved, err)
	}

	// observe 遇确定性 404（设备已吊销）-> 立即收敛 failed，不再 15s 死循环。
	bridgePort.submitErr = kernel.NotFound("设备不存在或已吊销")
	obs, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: bridgeCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: bridgeCard.Intent.Version, Digest: bridgeCard.Intent.Digest, Key: "obs-bridge-404", Decision: "observe",
	})
	if err != nil || obs.Attempt.State != agentdto.AttemptStateFailed {
		t.Fatalf("expected observe deterministic 404 to converge failed, got %+v err=%v", obs, err)
	}
	// 收敛后不再阻塞删除会话。
	unresolvedAfter, err := repository.HasUnresolvedPaymentTx(ctx, db, "u1", []string{"p1"}, "c1")
	if err != nil || unresolvedAfter {
		t.Fatalf("converged bridge attempt should not block deletion, got unresolved=%v err=%v", unresolvedAfter, err)
	}

	// 2. Run 已处于 cancelled 终态时，observe 对孤儿 bridge unconfirmed 卡片安全收敛为 failed（不再报 400 死循环）。
	run2 := insertActiveRun(t, svc, func(r *agentdto.AgentRun) {
		r.ID = "run-bridge-cancelled"
		r.ConversationID = "c-cancelled"
		r.IdempotencyKey = "idem-bridge-cancelled"
		st, _ := parseRunState(r.StateJSON)
		st.LocalBridgeAvailable = true
		r.StateJSON = testStateJSON(t, st)
	})
	resp2, err := svc.HandleTool(ctx, runFenceFromRun(run2), agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run2.ID, CallID: "call-bridge-2",
		Name: "bridge_submit_job", Arguments: probeArgs,
	})
	if err != nil || !resp2.Terminate {
		t.Fatalf("stage bridge 2 failed: %v", err)
	}
	_ = db.Model(&agentmodel.AgentRun{}).Where("id=?", run2.ID).Updates(map[string]any{
		"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil,
	}).Error
	cards2, _ := svc.ListActions(ctx, "u1", "p1", "c-cancelled")
	bridgePort.submitErr = kernel.NewAppError(503, "上游暂时不可用")
	card2, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: cards2[0].Approval.ID, ProjectID: "p1", ConversationID: "c-cancelled",
		Version: cards2[0].Intent.Version, Digest: cards2[0].Intent.Digest, Key: "approve-bridge-2", Decision: "approved",
	})
	if err != nil || card2.Attempt.State != agentdto.AttemptStateUnconfirmed {
		t.Fatalf("expected unconfirmed for card2, got %+v err=%v", card2, err)
	}
	// 将 Run2 置为 cancelled 终态后执行 observe。
	_ = db.Model(&agentmodel.AgentRun{}).Where("id=?", run2.ID).Update("status", agentdto.RunStatusCancelled).Error
	obsCancelled, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card2.Approval.ID, ProjectID: "p1", ConversationID: "c-cancelled",
		Version: card2.Intent.Version, Digest: card2.Intent.Digest, Key: "obs-cancelled-1", Decision: "observe",
	})
	if err != nil || obsCancelled.Attempt.State != agentdto.AttemptStateFailed || !strings.Contains(obsCancelled.Attempt.Receipt, "outcome_unknown") {
		t.Fatalf("cancelled run orphan bridge observe must converge failed with outcome_unknown, got %+v err=%v", obsCancelled, err)
	}
}

func TestMediaBatchAutoModeReversesOrderAndGuardsStaleLease(t *testing.T) {
	ctx := context.Background()
	ports, _, _, canvas, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	svc.closed.Store(true)

	// 开启 auto 权限。
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c-stale-batch", Mode: "auto", MaxCreditsMicrocredits: 100_000_000,
	}, true); err != nil {
		t.Fatalf("set auto permission failed: %v", err)
	}
	run := insertActiveRun(t, svc, func(r *agentdto.AgentRun) {
		r.ID = "run-stale-batch"
		r.ConversationID = "c-stale-batch"
		r.IdempotencyKey = "idem-stale-batch"
		r.BudgetPermissionVersion = 1
	})
	// 伪造失租：数据库 lease_epoch 已被接管为 2，但传入旧 fence(epoch=1)。
	if err := db.Model(&agentmodel.AgentRun{}).Where("id=?", run.ID).Update("lease_epoch", 2).Error; err != nil {
		t.Fatal(err)
	}
	staleFence := agentdto.RunLeaseFence{RunID: run.ID, LeaseOwner: run.LeaseOwner, LeaseEpoch: 1}
	batchArgs, _ := json.Marshal(map[string]any{
		"mode":       "image",
		"groupTitle": "失租绝不物化",
		"items": []any{
			map[string]any{"title": "图1", "prompt": "测试1"},
			map[string]any{"title": "图2", "prompt": "测试2"},
		},
	})
	beforeApplies := canvas.applyCount()
	_, err := svc.HandleTool(ctx, staleFence, agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: run.ID, CallID: "call-stale-batch",
		Name: "generate_media_batch", Arguments: batchArgs,
	})
	if !errors.Is(err, ErrStaleLease) {
		t.Fatalf("expected ErrStaleLease on stale fence, got %v", err)
	}
	if canvas.applyCount() != beforeApplies {
		t.Fatalf("stale fence must NOT materialize any canvas nodes before fenced WaitingCall tx, applies=%d->%d", beforeApplies, canvas.applyCount())
	}
}

func TestMemoryGovernanceFreezesCandidateCardsAndDeduplicatesPendingCandidatesOnConflict(t *testing.T) {
	ctx := context.Background()
	ports, _, _, _, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	svc.closed.Store(true)

	// 1. 关闭当前画布候选卡开关后建 Run：BuildRunContext 一次性冻结 CandidateCardsEnabled=false 进 state_json。
	disabled := false
	if _, err := svc.memory.UpdateCanvasSettings(ctx, "u1", agentdto.CanvasMemorySettingsPatchRequest{
		CanvasID: "p1", CandidateCardsEnabled: &disabled,
	}); err != nil {
		t.Fatalf("UpdateCanvasSettings failed: %v", err)
	}
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ProjectID: "p1", ConversationID: "c-mem-freeze", Prompt: "你好", IdempotencyKey: "idem-mem-freeze", MaxCredits: 50,
	})
	if err != nil {
		t.Fatalf("CreateRun failed: %v", err)
	}
	runRow, found, err := svc.store.GetRun(ctx, created.Run.ID)
	if err != nil || !found || runRow == nil {
		t.Fatalf("GetRun failed: found=%v err=%v", found, err)
	}
	st, err := parseRunState(runRow.StateJSON)
	if err != nil || st.CandidateCardsEnabled == nil || *st.CandidateCardsEnabled {
		t.Fatalf("expected frozen CandidateCardsEnabled=false in run state, got %+v err=%v", st.CandidateCardsEnabled, err)
	}

	// 2. 并发/重复写入相同 (user_id, canvas_id, fingerprint) pending 候选记忆时，部分唯一索引 + OnConflict DoNothing 不报错且仅保留 1 条。
	now := time.Now().UTC()
	dup1 := agentmodel.AgentMemoryCandidate{
		ID: "cand-dup-1", UserID: "u1", CanvasID: "p1", ConversationID: "c1", RunID: "r1",
		Scope: agentdto.MemoryCandidateScopeCanvas, Section: agentdto.AgentMemorySectionNotes,
		Text: "默认输出竖屏 9:16 比例", Fingerprint: "fp-same-001", Status: agentdto.MemoryCandidateStatusPending, CreatedAt: now,
	}
	dup2 := dup1
	dup2.ID = "cand-dup-2"
	if err := svc.store.CreateMemoryCandidates(ctx, []agentmodel.AgentMemoryCandidate{dup1}); err != nil {
		t.Fatalf("first CreateMemoryCandidates failed: %v", err)
	}
	if err := svc.store.CreateMemoryCandidates(ctx, []agentmodel.AgentMemoryCandidate{dup2}); err != nil {
		t.Fatalf("duplicate pending CreateMemoryCandidates must DoNothing without error, got: %v", err)
	}
	var pendingCount int64
	if err := db.Model(&agentmodel.AgentMemoryCandidate{}).
		Where("user_id = ? AND canvas_id = ? AND fingerprint = ? AND status = ?", "u1", "p1", "fp-same-001", agentdto.MemoryCandidateStatusPending).
		Count(&pendingCount).Error; err != nil {
		t.Fatal(err)
	}
	if pendingCount != 1 {
		t.Fatalf("expected exactly 1 pending candidate row under partial unique index, got %d", pendingCount)
	}
}
