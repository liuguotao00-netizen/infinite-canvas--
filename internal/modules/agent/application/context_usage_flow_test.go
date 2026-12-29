package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func findContextUsageEvents(t *testing.T, svc *Service, runID string) []agentdto.ContextUsagePayload {
	t.Helper()
	var out []agentdto.ContextUsagePayload
	for _, event := range eventsForRun(t, svc, runID) {
		if event.Kind != agentdto.EventContextUsage {
			continue
		}
		var payload agentdto.ContextUsagePayload
		if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
			t.Fatalf("context_usage 载荷损坏: %s err=%v", event.PayloadJSON, err)
		}
		out = append(out, payload)
	}
	return out
}

func latestUsageForScope(payloads []agentdto.ContextUsagePayload, scope string) *agentdto.ContextUsagePayload {
	for index := len(payloads) - 1; index >= 0; index-- {
		if payloads[index].Scope == scope {
			copyPayload := payloads[index]
			return &copyPayload
		}
	}
	return nil
}

func TestContextUsageContractFixtureAcceptedByApplication(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "testdata", "agent-context-usage", "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	for index, item := range items {
		payload, err := agentservice.DecodeStrictContextUsagePayload(item)
		if err != nil {
			t.Fatalf("样本 %d 无法解码: %v", index, err)
		}
		if _, err := json.Marshal(payload); err != nil {
			t.Fatal(err)
		}
	}
}

func TestModelGatewayPublishesGatewayEstimateThenCalibratedProviderUsage(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	inputTokens := int64(1000)
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{
			Text: "完成", TaskID: "task-usage-1", InputTokens: &inputTokens,
			ContextWindow: 128000, MaxOutputTokens: 16384, Wire: "chat_completions",
		}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.Prompt = "请读取画布"
		state.Model.ContextWindowConfigured = true
		state.Model.SafeContextWindow = 128000
		state.Model.SafeMaxTokens = 16384
		run.StateJSON = encodeRunState(state)
	})
	ctx := context.Background()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, SystemPrompt: "系统规则",
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"请读取画布"}`)},
	})
	if err != nil || resp.ErrorCode != "" {
		t.Fatalf("HandleModel 失败: %+v err=%v", resp, err)
	}
	usages := findContextUsageEvents(t, svc, testRunID)
	if len(usages) < 2 {
		t.Fatalf("应至少产生初估与实报两条用量事件: %+v", usages)
	}
	if usages[0].Source != agentdto.ContextUsageSourceGatewayEstimate || usages[0].Tokens == nil || *usages[0].Tokens <= 0 {
		t.Fatalf("首条应为网关初估: %+v", usages[0])
	}
	if usages[0].ContextWindow == nil || *usages[0].ContextWindow != 128000 || usages[0].MaxOutputTokens == nil || *usages[0].MaxOutputTokens != 16384 ||
		usages[0].InputBudget == nil || *usages[0].InputBudget != 106496 {
		t.Fatalf("显式配置安全窗口时，首条网关初估应直接携带预算供生成中进度槽稳定展示: %+v", usages[0])
	}
	latest := usages[len(usages)-1]
	if latest.Scope != agentdto.ContextUsageScopeModelInput || latest.Source != agentdto.ContextUsageSourceProviderInput ||
		latest.Tokens == nil || *latest.Tokens != 1000 || latest.Step != 1 || latest.Attempt != 1 {
		t.Fatalf("实报快照错误: %+v", latest)
	}
	if latest.ContextWindow == nil || *latest.ContextWindow != 128000 || latest.MaxOutputTokens == nil || *latest.MaxOutputTokens != 16384 ||
		latest.InputBudget == nil || *latest.InputBudget != 106496 {
		t.Fatalf("执行限制/预算未补齐: %+v", latest)
	}
	var breakdownSum int64
	for _, entry := range latest.Breakdown {
		breakdownSum += entry.Tokens
	}
	if breakdownSum != 1000 || len(latest.Breakdown) == 0 {
		t.Fatalf("校准分类合计错误: %+v", latest.Breakdown)
	}

	// 无供应商实报时保留网关来源，但用执行事实补齐可确认预算。
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{
			Text: "第二步", TaskID: "task-usage-2", ContextWindow: 128000, MaxOutputTokens: 16384, Wire: "chat_completions",
		}, nil
	}
	if _, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, SystemPrompt: "系统规则",
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	all := findContextUsageEvents(t, svc, testRunID)
	var step2Gateway *agentdto.ContextUsagePayload
	for index := range all {
		if all[index].Step == 2 && all[index].Source == agentdto.ContextUsageSourceGatewayEstimate && all[index].InputBudget != nil && *all[index].InputBudget == 106496 {
			step2Gateway = &all[index]
		}
	}
	if step2Gateway == nil || step2Gateway.Tokens == nil || *step2Gateway.Tokens <= 0 {
		t.Fatalf("缺少补齐预算的网关快照: %+v", all)
	}
}

type unavailableTokenCounter struct{}

func (unavailableTokenCounter) CountText(string) agentservice.TokenCount {
	return agentservice.TokenCount{Available: false, Method: "heuristic"}
}

// TestCountingFailureOnlyDegradesUsageDisplay 验证计数失败不改变模型请求、任务结果和业务事件，
// 只跳过网关初估；供应商实报到达时仍保留总量与预算但省略不可信分类。
func TestCountingFailureOnlyDegradesUsageDisplay(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	ports.Execution.TokenCounter = unavailableTokenCounter{}
	inputTokens := int64(1000)
	modelStep.execute = func(input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
		if onDelta != nil {
			onDelta("text", "回答")
		}
		return agentdto.ModelStepResult{
			Text: "回答", TaskID: "task-count-failure", TaskFacts: map[string]any{"fact": "kept"},
			InputTokens: &inputTokens, ContextWindow: 128000, MaxOutputTokens: 16384, Wire: "chat_completions",
		}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, SystemPrompt: "系统规则",
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"生成回答"}`)},
	})
	if err != nil || resp.ErrorCode != "" || resp.Text != "回答" || resp.TaskID != "task-count-failure" {
		t.Fatalf("计数失败不得改变模型结果: %+v err=%v", resp, err)
	}
	if calls := modelStep.snapshot(); len(calls) != 1 {
		t.Fatalf("计数失败不得触发重复模型调用: %d", len(calls))
	}
	events := eventsForRun(t, svc, testRunID)
	businessKinds := map[string]bool{}
	usages := findContextUsageEvents(t, svc, testRunID)
	for _, event := range events {
		if event.Kind != agentdto.EventContextUsage {
			businessKinds[event.Kind] = true
		}
	}
	if !businessKinds[agentdto.EventTaskFacts] {
		t.Fatalf("业务事件缺失: %v", businessKinds)
	}
	if len(usages) != 1 {
		t.Fatalf("计数失败时应只发布供应商实报，不应发布不可信初估: %+v", usages)
	}
	latest := usages[0]
	if latest.Source != agentdto.ContextUsageSourceProviderInput || latest.Tokens == nil || *latest.Tokens != 1000 {
		t.Fatalf("供应商实报总量错误: %+v", latest)
	}
	if latest.Breakdown != nil {
		t.Fatalf("计数失败不得发布伪造分类: %+v", latest.Breakdown)
	}
	if latest.InputBudget == nil || *latest.InputBudget != 106496 || latest.ContextWindow == nil || *latest.ContextWindow != 128000 {
		t.Fatalf("计数失败仍应保留可确认预算: %+v", latest)
	}
}

func TestPureUsageEventsDoNotAdvanceRevisionAndRespectOrdering(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	before, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found {
		t.Fatal(err)
	}
	revisionBefore, updatedBefore, stateBefore := before.Revision, before.UpdatedAt, before.StateJSON

	provider := agentdto.ContextUsageSourceProviderInput
	payload := agentservice.NewModelInputAvailable(1, 1, provider, 100, []agentdto.ContextBreakdownEntry{{Key: agentservice.ContextCategoryOther, Tokens: 100}}, 128000, 16384, 106496)
	committed, err := svc.appendPureUsageEvent(ctx, testRunID, before.LeaseOwner, before.LeaseEpoch, payload)
	if err != nil || !committed {
		t.Fatalf("写入用量失败: %v %v", committed, err)
	}
	duplicate, err := svc.appendPureUsageEvent(ctx, testRunID, before.LeaseOwner, before.LeaseEpoch, payload)
	if err != nil || duplicate {
		t.Fatalf("相同快照应去重: %v %v", duplicate, err)
	}
	// 同一尝试的旧网关初估不能覆盖供应商实报。
	oldGateway := agentservice.NewModelInputAvailable(1, 1, agentdto.ContextUsageSourceGatewayEstimate, 90, nil, 0, 0, 0)
	if changed, err := svc.appendPureUsageEvent(ctx, testRunID, before.LeaseOwner, before.LeaseEpoch, oldGateway); err != nil || changed {
		t.Fatalf("旧初估不得覆盖同尝试实报: %v %v", changed, err)
	}
	// 新的尝试可以更新并替换当前快照。
	nextAttempt := agentservice.NewModelInputAvailable(1, 2, agentdto.ContextUsageSourceGatewayEstimate, 95, nil, 0, 0, 0)
	if changed, err := svc.appendPureUsageEvent(ctx, testRunID, before.LeaseOwner, before.LeaseEpoch, nextAttempt); err != nil || !changed {
		t.Fatalf("新尝试快照写入失败: %v %v", changed, err)
	}
	// 迟到失效不能清除新尝试。
	if changed, err := svc.appendPureUsageEvent(ctx, testRunID, before.LeaseOwner, before.LeaseEpoch, agentservice.NewModelInputInvalidated(1, 1, "retry")); err != nil || changed {
		t.Fatalf("迟到失效应被拒绝: %v %v", changed, err)
	}
	after, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found {
		t.Fatal(err)
	}
	if after.Revision != revisionBefore || !after.UpdatedAt.Equal(updatedBefore) || after.StateJSON != stateBefore || after.Status != before.Status {
		t.Fatalf("纯统计事件不得推进业务版本/状态: before=%+v after=%+v", before, after)
	}
	// 插入多条用量后同版本业务 CAS 仍成功，真实旧版本冲突仍被拒绝。
	ok, err := svc.store.UpdateRunCAS(ctx, testRunID, revisionBefore, map[string]any{"revision": revisionBefore + 1, "updated_at": time.Now().UTC()})
	if err != nil || !ok {
		t.Fatalf("同版本业务 CAS 应成功: %v %v", ok, err)
	}
	ok, err = svc.store.UpdateRunCAS(ctx, testRunID, revisionBefore, map[string]any{"revision": revisionBefore + 2, "updated_at": time.Now().UTC()})
	if err != nil || ok {
		t.Fatalf("旧版本业务 CAS 应失败: %v %v", ok, err)
	}
}

func TestBridgeSessionUsageStrictValidationAndCompactionInvalidation(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	send := func(raw string) error {
		return svc.HandleEvent(ctx, testFence(testRunID), agentdto.BridgeEventRequest{ProtocolVersion: 1, RunID: testRunID, Event: json.RawMessage(raw)})
	}
	before, _, _ := svc.store.GetRun(ctx, testRunID)
	if err := send(`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":320,"contextWindow":128000}`); err != nil {
		t.Fatal(err)
	}
	// 相同快照不重复落库。
	if err := send(`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":320,"contextWindow":128000}`); err != nil {
		t.Fatal(err)
	}
	usages := findContextUsageEvents(t, svc, testRunID)
	if len(usages) != 1 || usages[0].Scope != agentdto.ContextUsageScopeSession || *usages[0].Tokens != 320 {
		t.Fatalf("会话估算落库错误: %+v", usages)
	}
	for _, invalid := range []string{
		`{"type":"context_usage","tokens":123,"contextWindow":128000}`,
		`{"type":"context_usage","schemaVersion":1,"scope":"model_input","state":"available","source":"provider_input","step":1,"attempt":1,"tokens":10}`,
		`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":12.5}`,
		`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":-1}`,
		`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":10,"step":1}`,
		`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":10,"extra":true}`,
	} {
		if err := send(invalid); err == nil {
			t.Fatalf("应拒绝非法 Pi 用量事件: %s", invalid)
		}
	}
	after, _, _ := svc.store.GetRun(ctx, testRunID)
	if after.Revision != before.Revision || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("Pi 用量事件不得推进 Run revision: before=%+v after=%+v", before, after)
	}

	// 模型输入快照也加入后，压缩成功分别失效两个范围。
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, before.LeaseOwner, before.LeaseEpoch, agentservice.NewModelInputAvailable(2, 1, agentdto.ContextUsageSourceGatewayEstimate, 500, nil, 0, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"compaction_end"}`); err != nil {
		t.Fatal(err)
	}
	usages = findContextUsageEvents(t, svc, testRunID)
	latestModel := latestUsageForScope(usages, agentdto.ContextUsageScopeModelInput)
	latestSession := latestUsageForScope(usages, agentdto.ContextUsageScopeSession)
	if latestModel == nil || latestModel.State != agentdto.ContextUsageStateInvalidated || latestModel.Reason != "compacted" || latestModel.Step != 2 || latestModel.Attempt != 1 {
		t.Fatalf("模型输入未失效: %+v", latestModel)
	}
	if latestSession == nil || latestSession.State != agentdto.ContextUsageStateInvalidated || latestSession.Reason != "compacted" {
		t.Fatalf("会话估算未失效: %+v", latestSession)
	}

	// 压缩失败保留上次可信快照。
	if err := send(`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":640,"contextWindow":128000}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"compaction_end","errorMessage":"压缩失败"}`); err != nil {
		t.Fatal(err)
	}
	usages = findContextUsageEvents(t, svc, testRunID)
	latestSession = latestUsageForScope(usages, agentdto.ContextUsageScopeSession)
	if latestSession == nil || latestSession.State != agentdto.ContextUsageStateAvailable || *latestSession.Tokens != 640 {
		t.Fatalf("压缩失败不应清除可信快照: %+v", latestSession)
	}
}

func TestProjectionV2IncludesLatestUsageIncludingInvalidated(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, agentservice.NewModelInputAvailable(3, 1, agentdto.ContextUsageSourceProviderInput, 800, []agentdto.ContextBreakdownEntry{{Key: agentservice.ContextCategoryOther, Tokens: 800}}, 128000, 16384, 106496)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, agentservice.NewModelInputInvalidated(3, 1, "route_changed")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, agentservice.NewSessionAvailable(250, 128000)); err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.GetRun(ctx, "u1", testRunID)
	if err != nil || snapshot.Projection == nil {
		t.Fatalf("快照投影缺失: %+v err=%v", snapshot, err)
	}
	if snapshot.Projection.Version != 2 || agentdto.SnapshotProjectionVersion != 2 {
		t.Fatalf("投影版本错误: %+v", snapshot.Projection)
	}
	if snapshot.Projection.ContextUsage == nil || len(snapshot.Projection.ContextUsage) != 2 {
		t.Fatalf("投影应含两个范围最新记录: %+v", snapshot.Projection.ContextUsage)
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"contextUsage":[`) {
		t.Fatalf("快照 JSON 必须携带 contextUsage 列表: %s", raw)
	}
	for _, record := range snapshot.Projection.ContextUsage {
		if record.Sequence <= 0 || record.Sequence > snapshot.Projection.EventWatermark {
			t.Fatalf("投影用量序号超出水位: %+v watermark=%d", record, snapshot.Projection.EventWatermark)
		}
		if record.Payload.Scope == agentdto.ContextUsageScopeModelInput {
			if record.Payload.State != agentdto.ContextUsageStateInvalidated || record.Payload.Reason != "route_changed" {
				t.Fatalf("投影必须采用最新失效记录而非更老值: %+v", record.Payload)
			}
		}
	}
}

func TestCancelRunInvalidatesActiveSnapshotsBeforeTerminal(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, agentservice.NewModelInputAvailable(2, 1, agentdto.ContextUsageSourceGatewayEstimate, 420, nil, 0, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, agentservice.NewSessionAvailable(640, 128000)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelRun(ctx, "u1", testRunID); err != nil {
		t.Fatal(err)
	}
	events := eventsForRun(t, svc, testRunID)
	cancelIndex := -1
	invalidatedSeen := map[string]bool{}
	for index, event := range events {
		if event.Kind == agentdto.EventRunCancelled {
			cancelIndex = index
		}
		if event.Kind == agentdto.EventContextUsage {
			var payload agentdto.ContextUsagePayload
			if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.State == agentdto.ContextUsageStateInvalidated && payload.Reason == "cancelled" {
				if cancelIndex >= 0 {
					t.Fatalf("取消失效必须在终态关闭前写入")
				}
				invalidatedSeen[payload.Scope] = true
			}
		}
	}
	if cancelIndex < 0 || !invalidatedSeen[agentdto.ContextUsageScopeModelInput] || !invalidatedSeen[agentdto.ContextUsageScopeSession] {
		t.Fatalf("取消前未失效两个范围: cancelIndex=%d scopes=%v events=%+v", cancelIndex, invalidatedSeen, events)
	}
}

func TestConcurrentBusinessAndUsageEventsShareSequenceOrdering(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	second := NewService(db, Ports{}, Config{
		InstanceID: "test-instance-2", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, svc.logger, svc.metrics)
	t.Cleanup(func() { second.Close(time.Second) })

	notify, unsubscribe := svc.Broker().Subscribe(testRunID)
	defer unsubscribe()

	// 失租写入与事务回滚必须零落库零广播。
	if _, err := svc.appendPureUsageEvent(ctx, testRunID, "wrong-owner", run.LeaseEpoch, agentservice.NewSessionAvailable(1, 128000)); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("失租统计写入应被拒绝: %v", err)
	}
	select {
	case <-notify:
		t.Fatal("被拒绝的统计写入不得广播")
	default:
	}
	revisionBefore := run.Revision
	if _, err := svc.withFencedRunTx(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		_ = emit(agentdto.EventMessageDelta, agentdto.MessageDeltaPayload{MessageID: "m1", Delta: "rollback"})
		return nil, errors.New("force rollback")
	}); err == nil {
		t.Fatal("预期事务失败")
	}
	select {
	case <-notify:
		t.Fatal("回滚事务不得广播")
	default:
	}
	rolledBack, _, _ := svc.store.GetRun(ctx, testRunID)
	if rolledBack.Revision != revisionBefore || len(findContextUsageEvents(t, svc, testRunID)) != 0 {
		t.Fatalf("回滚事务不得落库事件或推进版本: %+v", rolledBack)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 20; i++ {
		target := svc
		if i%2 == 1 {
			target = second
		}
		wg.Add(1)
		go func(index int, target *Service) {
			defer wg.Done()
			payload := agentservice.NewSessionAvailable(int64(1000+index), 128000)
			if _, err := target.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, payload); err != nil {
				errs <- fmt.Errorf("usage %d: %w", index, err)
			}
		}(i, target)
	}
	for i := 0; i < 10; i++ {
		target := svc
		if i%2 == 1 {
			target = second
		}
		wg.Add(1)
		go func(index int, target *Service) {
			defer wg.Done()
			_, err := target.withFencedRunTx(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
				return nil, emit(agentdto.EventMessageDelta, agentdto.MessageDeltaPayload{MessageID: "m1", Delta: fmt.Sprintf("d%d", index)})
			})
			if err != nil {
				errs <- fmt.Errorf("business %d: %w", index, err)
			}
		}(i, target)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发写入失败: %v", err)
	}
	events := eventsForRun(t, svc, testRunID)
	seen := map[int64]bool{}
	usageCount, businessCount := 0, 0
	for index, event := range events {
		if seen[event.Sequence] {
			t.Fatalf("重复事件序号: %d", event.Sequence)
		}
		seen[event.Sequence] = true
		if event.Sequence != int64(index+1) {
			t.Fatalf("事件序号不连续: index=%d seq=%d", index, event.Sequence)
		}
		switch event.Kind {
		case agentdto.EventContextUsage:
			usageCount++
		case agentdto.EventMessageDelta:
			businessCount++
		}
	}
	if usageCount != 20 || businessCount != 10 {
		t.Fatalf("并发事件丢失: usage=%d business=%d", usageCount, businessCount)
	}
	reloaded, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found {
		t.Fatal(err)
	}
	if reloaded.Revision != run.Revision+10 {
		t.Fatalf("业务版本应只被 10 次业务提交推进: got=%d want=%d", reloaded.Revision, run.Revision+10)
	}
}

func TestInjectInspectedImagesPreservesContextUsageBreakdown(t *testing.T) {
	// 注入非 data: URL 的画布看图资源（/api/resources/.../file + storageKey）后，
	// 必须复用 StagedImageInspection 已知宽高完成上下文估算，保留 7 类明细而不再回退为「分类暂不可用」。
	state := &runState{
		PendingImageInspections: []agentdto.StagedImageInspection{
			{
				CallID:     "call-inspect-1",
				NodeID:     "img-node-1",
				Title:      "主图05",
				StorageKey: "resource:res-inspect-1",
				ImageURL:   "/api/resources/res-inspect-1/file",
				Width:      1254,
				Height:     1254,
				Bytes:      2216808,
				Receipt:    map[string]any{"nodeId": "img-node-1", "width": 1254, "height": 1254},
			},
		},
	}
	baseMessages := []map[string]any{
		{"role": "user", "content": "请检查主图05"},
		{"role": "assistant", "toolCalls": []map[string]any{{"id": "call-inspect-1", "name": "canvas_inspect_image"}}},
		{"role": "tool", "toolCallId": "call-inspect-1", "content": `{"ok":true,"attached":1}`},
	}
	baseSources := []prompting.MessageSource{
		prompting.DefaultConversationSource(),
		prompting.DefaultConversationSource(),
		prompting.DefaultConversationSource(),
	}
	outMessages, outSources := injectInspectedImagesWithSources(baseMessages, baseSources, state, 4)
	estimate := prompting.EstimateModelInputUsage(
		[]prompting.PromptSection{{Category: agentservice.ContextCategorySystemPrompt, Text: "系统提示词"}},
		outMessages,
		outSources,
		nil,
		nil,
		nil,
		nil,
	)
	if !estimate.Available || len(estimate.Breakdown) == 0 {
		t.Fatalf("注入资源 URL 看图后估算不应失效: %+v", estimate)
	}
	var canvasTokens int64
	for _, entry := range estimate.Breakdown {
		if entry.Key == agentservice.ContextCategoryCanvasContext {
			canvasTokens = entry.Tokens
		}
	}
	if canvasTokens <= 0 {
		t.Fatalf("画布与引用素材分类应包含图片估算 Token: %+v", estimate.Breakdown)
	}
}
