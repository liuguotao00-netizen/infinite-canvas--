package application

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
)

type agentEventContractGolden struct {
	Events          []agentdto.RunEvent       `json:"events"`
	EphemeralDeltas []agentdto.EphemeralDelta `json:"ephemeralDeltas"`
	Snapshots       []agentdto.RunSnapshot    `json:"snapshots"`
}

// TestAgentEventContractGoldenFixtures 使用真实后端构造器生成覆盖全部 24 类事件、临时增量与快照投影的跨端黄金样例。
// 前端 agent-run-contract.test.ts 直接消费同一份文件并用严格 Zod Schema 与归约器交叉校验，杜绝两套手写假样例脱节。
func TestAgentEventContractGoldenFixtures(t *testing.T) {
	golden := buildAgentEventContractGolden(t)
	raw, err := json.MarshalIndent(golden, "", "  ")
	if err != nil {
		t.Fatalf("序列化黄金样例失败: %v", err)
	}
	raw = append(raw, '\n')

	goldenPath := filepath.Join("..", "..", "..", "..", "testdata", "agent-events", "contract.golden.json")
	if os.Getenv("UPDATE_AGENT_EVENT_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("创建黄金样例目录失败: %v", err)
		}
		if err := os.WriteFile(goldenPath, raw, 0o644); err != nil {
			t.Fatalf("写入黄金样例失败: %v", err)
		}
		return
	}

	existing, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("读取黄金样例失败（首次生成请执行 UPDATE_AGENT_EVENT_GOLDEN=1 go test -run TestAgentEventContractGoldenFixtures ./internal/modules/agent/application）: %v", err)
	}
	if string(existing) != string(raw) {
		t.Fatalf("后端事件契约黄金样例发生漂移，请确认跨端契约后使用 UPDATE_AGENT_EVENT_GOLDEN=1 同步更新并运行前端 agent-run-contract.test.ts")
	}
}

func buildAgentEventContractGolden(t *testing.T) agentEventContractGolden {
	t.Helper()
	svc := &Service{}
	runID := "run-golden-1"
	fixedTime := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	hash := strings.Repeat("a", 64)

	// 1. 真实走一遍参数纠偏状态机：第 1 次失败 correcting → 修正成功 recovered；另一工具连续 4 次失败触发 exhausted(attempt=4, maxAttempts=3)。
	state := &runState{Step: 1}
	failRes1 := map[string]any{
		"ok": false, "code": "tool_validation_failed", "message": "phase 必填",
		"errorClass": agentdto.ErrorClassInvalidArguments, "field": "phase", "issue": "missing_required",
	}
	failClass1 := agentservice.ClassifyToolResult(failRes1)
	g1, a1, m1, st1 := svc.applyCorrectionInState(state, runID, "set_agent_state", "call-corr-1", failClass1, failRes1)
	failedCorrecting := buildToolFailedPayload("call-corr-1", "set_agent_state", failClass1, failRes1, &toolCorrectionMeta{GroupID: g1, Attempt: a1, MaxAttempts: m1, Status: st1})

	state.Step = 2
	okRes := map[string]any{"ok": true, "summary": "状态已更新", "state": map[string]any{"phase": "references"}}
	okClass := agentservice.ClassifyToolResult(okRes)
	g2, a2, m2, st2 := svc.applyCorrectionInState(state, runID, "set_agent_state", "call-corr-2", okClass, okRes)
	completedRecovered := buildToolCompletedPayload("call-corr-2", "set_agent_state", okClass, okRes, &toolCorrectionMeta{GroupID: g2, Attempt: a2, MaxAttempts: m2, Status: st2})
	if completedRecovered.CorrectionStatus != agentdto.ToolCorrectionRecovered {
		t.Fatalf("预期 recovered，实际=%q", completedRecovered.CorrectionStatus)
	}

	var failedExhausted agentdto.ToolFailedPayload
	var exhaustedResult map[string]any
	for i := 1; i <= 4; i++ {
		state.Step = 2 + i
		res := map[string]any{
			"ok": false, "code": "tool_validation_failed", "message": "nodeId 必填",
			"errorClass": agentdto.ErrorClassInvalidArguments, "reason": agentdto.InvalidArgumentsReason,
		}
		cls := agentservice.ClassifyToolResult(res)
		gid, att, maxAtt, status := svc.applyCorrectionInState(state, runID, "get_node", "call-exh-"+string(rune('0'+i)), cls, res)
		if i == 4 {
			exhaustedResult = res
			failedExhausted = buildToolFailedPayload("call-exh-4", "get_node", cls, res, &toolCorrectionMeta{GroupID: gid, Attempt: att, MaxAttempts: maxAtt, Status: status})
		}
	}
	if failedExhausted.Attempt != 4 || failedExhausted.MaxAttempts != 3 || failedExhausted.CorrectionStatus != agentdto.ToolCorrectionExhausted {
		t.Fatalf("预期 exhausted(attempt=4, maxAttempts=3)，实际=%+v", failedExhausted)
	}

	// 2. 真实构造 tool_deferred（验证非法动作白名单收敛 + superseded_by_node 携带 userTaskId）。
	deferredRes := map[string]any{
		"ok": false, "code": agentdto.ToolDeferredSupersededByNode, "deferred": true,
		"reason": "用户已手动生成该节点", "userTaskId": "task-user-1", "requiredAction": "non_existent_action",
	}
	deferredClass := agentservice.ClassifyToolResult(deferredRes)
	deferredPayload := buildToolDeferredPayload("call-def-1", "generate_image", deferredClass, deferredRes)
	if deferredPayload.RequiredAction != agentdto.RequiredActionResend {
		t.Fatalf("预期非法 deferred requiredAction 收敛为 resend，实际=%q", deferredPayload.RequiredAction)
	}

	// 3. 真实构造等待调用、批量媒体进度（含内部 submitting -> submitted 映射）、上下文用量与快照投影。
	waiting := &agentmodel.WaitingCall{
		ID: "wait-1", Runtime: "api", Kind: agentdto.WaitingCallKindMediaBatch, CallID: "call-batch-1",
		ToolName: "generate_image_batch", FormID: "batch-b1:call-batch-1", FormVersion: 1, BatchID: "b1", Status: agentdto.WaitingCallStatusWaiting,
	}
	batchModel := &agentmodel.MediaBatch{ID: "b1", Mode: "image", Phase: agentdto.MediaBatchPhaseRunning, Concurrency: 2, TotalItems: 2}
	batchItems := []mediabatch.BatchItem{
		{Index: 0, NodeID: "n-1", Title: "主图01", Status: agentdto.MediaBatchItemSucceeded, Attempts: 1},
		{Index: 1, NodeID: "n-2", Title: "主图02", Status: agentdto.MediaBatchItemSubmitting, Attempts: 1},
	}
	batchProgress := mediabatch.BuildProgressPayload(batchModel, batchItems)

	usageModel := agentservice.NewModelInputAvailable(
		1, 1, agentdto.ContextUsageSourceProviderInput, 1200,
		[]agentdto.ContextBreakdownEntry{{Key: "system_prompt", Tokens: 400}, {Key: "conversation", Tokens: 800}},
		128000, 8192, 119808,
	)
	usageSession := agentservice.NewSessionInvalidated("compacted")

	// 4. 按连续 sequence 组装覆盖全部 24 类事件的确定性事件序列。
	var events []agentdto.RunEvent
	add := func(kind string, payload any) {
		rawPayload, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", kind, err)
		}
		events = append(events, agentdto.RunEvent{
			RunID: runID, Sequence: int64(len(events) + 1), Kind: kind,
			Payload: rawPayload, CreatedAt: fixedTime,
		})
	}

	add(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusRunning, Revision: 1})
	add(agentdto.EventMessageStart, agentdto.MessageStartPayload{MessageID: "msg-1", Role: "assistant"})
	add(agentdto.EventMessageDelta, agentdto.MessageDeltaPayload{MessageID: "msg-1", Delta: "正在处理"})
	add(agentdto.EventReasoningDelta, agentdto.MessageDeltaPayload{MessageID: "msg-1", Delta: "分析参数"})
	add(agentdto.EventMessageEnd, agentdto.MessageEndPayload{MessageID: "msg-1", Text: "已完成处理", Reasoning: "分析参数"})
	add(agentdto.EventToolStarted, agentdto.ToolStartedPayload{CallID: "call-corr-1", Name: "set_agent_state", Arguments: json.RawMessage(`{}`)})
	add(agentdto.EventToolFailed, failedCorrecting)
	add(agentdto.EventToolStarted, agentdto.ToolStartedPayload{CallID: "call-corr-2", Name: "set_agent_state", Arguments: json.RawMessage(`{"phase":"references"}`)})
	add(agentdto.EventToolCompleted, completedRecovered)
	add(agentdto.EventToolStarted, agentdto.ToolStartedPayload{CallID: "call-exh-4", Name: "get_node", Arguments: json.RawMessage(`{}`)})
	add(agentdto.EventToolFailed, failedExhausted)
	add(agentdto.EventToolPending, agentdto.ToolPendingPayload{CallID: "call-batch-1", Name: "generate_image_batch", Code: agentdto.ToolPendingWaitingMedia, WaitingCallID: "wait-1", BatchID: "b1", Kind: agentdto.WaitingCallKindMediaBatch})
	add(agentdto.EventWaitingCall, waitingCallEventPayload(waiting))
	add(agentdto.EventMediaBatchProgress, batchProgress)
	add(agentdto.EventToolDeferred, deferredPayload)
	add(agentdto.EventTaskFacts, map[string]any{"step": 1, "taskId": "task-1", "taskFacts": map[string]any{"status": "succeeded"}})
	add(agentdto.EventContextUsage, usageModel)
	add(agentdto.EventContextUsage, usageSession)
	add(agentdto.EventThinkingAdjusted, agentdto.ThinkingAdjustedPayload{From: "high", To: "off", Reason: "timeout", Attempt: 1})
	add(agentdto.EventModelRetry, agentdto.ModelRetryPayload{Attempt: 1, Step: 2, MessageID: "msg-1", ErrorCode: "max_tokens", Message: "输出截断，提升预算重试", RouteID: "r-1", ThinkingLevel: "off", BoostOutputBudget: true, DiscardTextRunes: 12, DiscardReasoningRunes: 4})
	add(agentdto.EventRouteChanged, agentdto.RouteChangedPayload{FromRouteID: "r-1", ToRouteID: "r-2", Step: 2})
	add(agentdto.EventCanvasChanged, agentdto.CanvasChangedPayload{ProjectID: "proj-1", Revision: 5, BaseRevision: 4, MutationID: "mut-1", Source: "agent", NodeIDs: []string{"n-1"}, Undo: &agentdto.CanvasUndoReceipt{RunID: runID, CanvasID: "proj-1", StepID: "call-corr-2", ExpectedSnapshotHash: hash}})
	add(agentdto.EventCanvasUndone, agentdto.CanvasUndonePayload{CanvasID: "proj-1", StepID: "call-corr-2", SnapshotHash: hash, Revision: 6, Reason: "用户撤销"})
	add(agentdto.EventCompaction, map[string]any{"type": "compaction_end", "reason": "threshold", "factsPreserved": true, "checkpointHash": hash, "checkpointVersion": 2})
	add(agentdto.EventMemoryUpdated, agentdto.MemoryUpdatedPayload{Status: "applied", RevisionID: "mrev-1", Summary: "记录偏好", Changes: []agentdto.MemoryChangeView{{Kind: "add", ID: "m-1", Section: "style", After: "极简白底"}}, CharCount: 20, Capacity: 4000, Revision: 1})
	add(agentdto.EventRunCompleted, agentdto.RunCompletedPayload{Text: "全部完成", State: "completed", Suggestions: []string{"继续生成细节图"}})
	add(agentdto.EventRunFailed, agentdto.RunErrorPayload{Code: "upstream_failure", Error: "上游超时"})
	add(agentdto.EventRunCancelled, agentdto.RunErrorPayload{Code: "cancelled", Error: "用户取消"})

	// 5. 经真实 buildToolProjectionEntry 构造快照投影，校验刷新后纠偏信息完整保留。
	okJSON, _ := json.Marshal(okRes)
	exhJSON, _ := json.Marshal(exhaustedResult)
	kind1, proj1, ok1 := buildToolProjectionEntry(agentdto.AgentToolCall{CallID: "call-corr-2", ToolName: "set_agent_state", Status: agentdto.ToolStatusCompleted, Outcome: agentdto.ToolOutcomeCompleted, ResultJSON: string(okJSON)}, nil, nil)
	kind2, proj2, ok2 := buildToolProjectionEntry(agentdto.AgentToolCall{CallID: "call-exh-4", ToolName: "get_node", Status: agentdto.ToolStatusFailed, ResultJSON: string(exhJSON)}, nil, nil)
	if !ok1 || !ok2 {
		t.Fatalf("构建工具快照投影失败: ok1=%v ok2=%v", ok1, ok2)
	}
	mustMarshal := func(value any) json.RawMessage {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal projection: %v", err)
		}
		return encoded
	}
	waitingProj := waitingCallEventPayload(waiting)
	latestSeq := int64(len(events))
	snapshot := agentdto.RunSnapshot{
		ID: runID, ProjectID: "proj-1", ConversationID: "conv-1", Status: agentdto.RunStatusRunning,
		Revision: 6, LatestEventSeq: latestSeq,
		ModelSelection: agentdto.ModelSelection{TextModel: "deepseek-v4"}, ThinkingLevel: "high",
		CreatedAt: fixedTime, UpdatedAt: fixedTime,
		Projection: &agentdto.RunSnapshotProjection{
			Version:        agentdto.SnapshotProjectionVersion,
			EventWatermark: latestSeq,
			Tools: []agentdto.RunToolProjection{
				{Kind: kind1, Payload: mustMarshal(proj1)},
				{Kind: kind2, Payload: mustMarshal(proj2)},
			},
			WaitingCall: &waitingProj,
			MediaBatch:  &batchProgress,
			ContextUsage: []agentdto.RunContextUsageProjection{
				{Sequence: 17, Payload: usageModel},
				{Sequence: 18, Payload: usageSession},
			},
		},
	}

	return agentEventContractGolden{
		Events: events,
		EphemeralDeltas: []agentdto.EphemeralDelta{
			{RunID: runID, MessageID: "msg-1", Kind: "text", Delta: "流式正文"},
			{RunID: runID, MessageID: "msg-1", Kind: "reasoning", Delta: "流式思考"},
		},
		Snapshots: []agentdto.RunSnapshot{snapshot},
	}
}

// TestProjectionRestoresCorrectionMetadataAndHardensDeferred 验证快照投影保留纠偏信息与 deferred 白名单收敛。
func TestProjectionRestoresCorrectionMetadataAndHardensDeferred(t *testing.T) {
	okJSON := `{"ok":true,"groupId":"corr-1","attempt":2,"maxAttempts":3,"correctionStatus":"recovered"}`
	kind, raw, ok := buildToolProjectionEntry(agentdto.AgentToolCall{
		CallID: "c1", ToolName: "set_agent_state", Status: agentdto.ToolStatusCompleted, Outcome: agentdto.ToolOutcomeCompleted, ResultJSON: okJSON,
	}, nil, nil)
	if !ok || kind != agentdto.EventToolCompleted {
		t.Fatalf("预期 tool_completed 投影，实际 kind=%q ok=%v", kind, ok)
	}
	completed, isCompleted := raw.(agentdto.ToolCompletedPayload)
	if !isCompleted || completed.CorrectionStatus != agentdto.ToolCorrectionRecovered || completed.GroupID != "corr-1" || completed.Attempt != 2 || completed.MaxAttempts != 3 {
		t.Fatalf("快照投影丢失纠偏信息: %+v", raw)
	}

	// approval_deferred 强制收敛为 resend，非法 requiredAction 收敛到白名单默认值。
	if got := agentservice.NormalizeDeferredRequiredAction("invalid_action", agentdto.ToolDeferredApprovalDeferred); got != agentdto.RequiredActionResend {
		t.Fatalf("approval_deferred 预期 resend，实际=%q", got)
	}
	if got := agentservice.NormalizeDeferredRequiredAction("bogus_action", agentdto.ToolDeferredCancelled); got != agentdto.RequiredActionReportToUser {
		t.Fatalf("cancelled 非法动作预期 report_to_user，实际=%q", got)
	}
}
