package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/toolgate"
	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/observability"
)

const defaultAgentHistoryMB int64 = 256

// errAgentHistoryPolicy 表示读取 Agent 历史容量策略失败；必须显式失败，不能静默回退为无限制。
var errAgentHistoryPolicy = errors.New("agent history policy unavailable")

func (s *Service) agentHistoryMaxBytes(ctx context.Context) (int64, error) {
	mb := defaultAgentHistoryMB
	if s.ports.Execution.RuntimePolicy != nil {
		info, err := s.ports.Execution.RuntimePolicy.ReadRuntimePolicy(ctx)
		if err != nil {
			return 0, fmt.Errorf("%w: %v", errAgentHistoryPolicy, err)
		}
		if info.AgentHistoryMB <= 0 {
			return 0, fmt.Errorf("%w: agentHistoryMB 必须为正数", errAgentHistoryPolicy)
		}
		mb = info.AgentHistoryMB
	}
	return mb << 20, nil
}

func (s *Service) runtimeToolSpecs(ctx context.Context, runID, userID string, state *runState, boundary string) ([]tools.ToolSpec, agentdto.ToolPolicy, error) {
	policy, err := s.loadToolPolicy(ctx, runID, userID, boundary)
	if err != nil {
		return nil, agentdto.ToolPolicy{}, err
	}
	allowed, _ := toolgate.Evaluate(toolRuntimeContext(state), policy)
	specs := toolSpecsFromDefinitions(allowed)
	for i := range specs {
		specs[i].Description = toolgate.SlimToolDescription(specs[i].Name, specs[i].Description)
	}
	return specs, policy, nil
}

func (s *Service) saveSessionSnapshot(ctx context.Context, fence agentdto.RunLeaseFence, jsonl string) error {
	if !fence.Valid() {
		return ErrStaleLease
	}
	runID := fence.RunID
	jsonl = strings.TrimSpace(jsonl)
	if jsonl == "" {
		return nil
	}
	if len(jsonl) > agentservice.MaxSessionSnapBytes {
		return errors.New("会话快照超出上限，拒绝截断")
	}
	for _, line := range strings.Split(strings.TrimSpace(jsonl), "\n") {
		if !json.Valid([]byte(line)) {
			return errors.New("Pi 会话快照格式无效")
		}
	}
	maxBytes, policyErr := s.agentHistoryMaxBytes(ctx)
	if policyErr != nil {
		return policyErr
	}
	if int64(len(jsonl)) > maxBytes {
		return repository.ErrPiSessionCapacityExceeded
	}
	// 行锁内读取最新 runState 并原地更新，避免事务外旧快照覆盖并发写入的字段。
	_, _, err := s.withFencedRunStateTx(ctx, fence, func(tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(string, any) error) (map[string]any, error) {
		now := time.Now().UTC()
		var resumingBatch []agentmodel.WaitingCall
		if run.ResumeEpoch > 0 {
			loadedBatch, batchErr := tx.ListResumingWaitingCallsForEpoch(ctx, runID, run.ResumeEpoch)
			if batchErr != nil {
				return nil, batchErr
			}
			resumingBatch = loadedBatch
		}
		if len(resumingBatch) == 0 && strings.TrimSpace(run.ResumeWaitingCallID) != "" {
			waiting, found, waitErr := tx.GetWaitingCallByID(ctx, run.ResumeWaitingCallID)
			if waitErr != nil {
				return nil, waitErr
			}
			if found && waiting != nil && waiting.RunID == runID && waiting.Status == agentdto.WaitingCallStatusResuming && waiting.ResumeEpoch == run.ResumeEpoch {
				resumingBatch = []agentmodel.WaitingCall{*waiting}
			}
		}
		// 恢复中不接受不含全部恢复阶段标识的快照，防止旧快照覆盖已注入证据。
		for i := range resumingBatch {
			if !strings.Contains(jsonl, resumingBatch[i].StageKey()) {
				return nil, errNoop
			}
		}
		latest, found, err := tx.LatestPiSessionByRun(ctx, runID)
		if err != nil {
			return nil, err
		}
		revision := int64(1)
		if found && latest != nil {
			revision = latest.Revision + 1
		}
		if found && latest != nil && latest.SessionJSONL == jsonl {
			revision = latest.Revision
		} else {
			// 每账号历史容量按运行时策略执行：先清理最旧会话快照；同一 Run 只保留最新快照，避免重复副本占满容量。
			if err := tx.EnsurePiSessionCapacity(ctx, run.UserID, runID, maxBytes, int64(len(jsonl))); err != nil {
				return nil, err
			}
			if err := tx.DeletePiSessionRevisionsForRun(ctx, runID); err != nil {
				return nil, err
			}
			session := &agentmodel.AgentPiSession{
				ID: uuid.NewString(), ConversationID: run.ConversationID, RunID: runID,
				Revision: revision, SessionJSONL: jsonl, CreatedAt: now, UpdatedAt: now,
			}
			if err := tx.CreatePiSession(ctx, session); err != nil {
				return nil, err
			}
		}
		state.SessionRevision = revision
		if len(resumingBatch) > 0 {
			for i := range resumingBatch {
				rw := &resumingBatch[i]
				injected, markErr := tx.MarkWaitingCallInjected(ctx, rw.ID, rw.FormID, rw.FormVersion, rw.ResumeEpoch, revision, now)
				if markErr != nil {
					return nil, markErr
				}
				if injected {
					rw.InjectedAt = &now
					rw.InjectedSessionRevision = revision
				}
			}
			// 若模型步已先行证明注入，快照到达后统一补确认消费与调用终态投影。
			if state.PendingConsumeWaitingCallID != "" {
				allConsumed := true
				for i := range resumingBatch {
					rw := &resumingBatch[i]
					consumed, consumeErr := tx.MarkWaitingCallConsumed(ctx, rw.ID, rw.FormID, rw.FormVersion, rw.ResumeEpoch, now)
					if consumeErr != nil {
						return nil, consumeErr
					}
					if consumed || rw.ConsumedAt != nil {
						rw.ConsumedAt = &now
						if _, finErr := s.finalizeWaitingToolCallTx(ctx, tx, runID, rw, rw.ResumeJSON, fence.LeaseEpoch, emit, now); finErr != nil {
							return nil, finErr
						}
					} else {
						allConsumed = false
					}
				}
				if allConsumed {
					state.PendingConsumeWaitingCallID = ""
				}
			}
		}
		return nil, nil
	})
	if errors.Is(err, errNoop) {
		return nil
	}
	return err
}

func mapFromAny(value any) map[string]any {
	if value == nil {
		return nil
	}
	if typed, ok := value.(map[string]any); ok {
		return typed
	}
	return nil
}

// HandleEvent 处理 Bridge /event：Pi 会话事件转 UI/事件日志，所有写入严格绑定会话不可变 RunLeaseFence。
func (s *Service) HandleEvent(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeEventRequest) (retErr error) {
	started := time.Now()
	defer func() {
		result := "ok"
		if retErr != nil {
			if errors.Is(retErr, ErrStaleLease) {
				result = "stale_lease"
			} else {
				result = "error"
			}
		}
		recordBridgeDuration(s.metrics, "event", result, started)
	}()
	if !fence.Valid() {
		return ErrStaleLease
	}
	if req.RunID != "" && req.RunID != fence.RunID {
		return ErrStaleLease
	}
	if req.ProtocolVersion != agentdto.BridgeProtocolVersion {
		return errors.New("Bridge 协议版本不一致")
	}
	var event map[string]any
	if err := json.Unmarshal(req.Event, &event); err != nil {
		return nil
	}
	eventType := stringValue(event["type"])
	switch eventType {
	case "session_snapshot":
		jsonl := stringValue(event["sessionJsonl"])
		return s.saveSessionSnapshot(ctx, fence, jsonl)
	case "message_start", "message_end":
		return s.handleMessageBoundaryEvent(ctx, fence, eventType, event)
	case "message_update":
		return s.handleMessageUpdateEvent(ctx, fence, event)
	case "context_usage":
		return s.handleContextUsageEvent(ctx, fence, req.Event)
	case "compaction_start", "compaction_end":
		run, _, err := s.loadActiveRunFenced(ctx, fence)
		if err != nil {
			return err
		}
		payload := map[string]any{"type": eventType}
		if reason := stringValue(event["reason"]); reason != "" {
			payload["reason"] = reason
		}
		if aborted, ok := event["aborted"].(bool); ok {
			payload["aborted"] = aborted
		}
		if errorMessage := stringValue(event["errorMessage"]); errorMessage != "" {
			payload["errorMessage"] = errorMessage
		}
		compactionFailed := false
		if eventType == "compaction_end" {
			// 原生压缩失败不删除确定性事实：刷新检查点并随事件回报，后续模型步继续注入。
			s.refreshProjectCheckpoint(ctx, run.UserID, run.ProjectID, run.ConversationID)
			if work, readErr := s.ConversationWork(ctx, run.UserID, agentdto.WorkRequest{Project: run.ProjectID, Conversation: run.ConversationID}, "read"); readErr == nil && work.Checkpoint != nil {
				payload["factsPreserved"] = true
				payload["checkpointHash"] = work.Checkpoint.Hash
				payload["checkpointVersion"] = work.Checkpoint.Version
			}
			if stringValue(event["errorMessage"]) != "" || event["aborted"] == true {
				payload["compactionFailed"] = true
				compactionFailed = true
			}
		}
		if err := s.appendBridgeEvent(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, agentdto.EventCompaction, payload); err != nil {
			return err
		}
		if eventType == "compaction_end" && !compactionFailed {
			s.invalidateUsageAfterCompaction(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch)
		}
		return nil
	case "agent_settled", "agent_start", "agent_end", "turn_start", "turn_end", "tool_execution_start", "tool_execution_update", "tool_execution_end", "thinking_level_changed":
		// 工具事件由 /tool 统一落库；thinking_level_changed 不覆盖用户选择。
		return nil
	default:
		// 未知事件安全记录，不崩溃、不改变 Run 状态；仍校验围栏确保失租旧会话被拒绝。
		if _, _, err := s.loadActiveRunFenced(ctx, fence); err != nil {
			return err
		}
		s.logger.Debug("agent unknown bridge event", "run_id", fence.RunID, "event_type", eventType, "lease_owner", fence.LeaseOwner, "lease_epoch", fence.LeaseEpoch)
		return nil
	}
}

func (s *Service) handleMessageBoundaryEvent(ctx context.Context, fence agentdto.RunLeaseFence, eventType string, event map[string]any) error {
	messageRaw, _ := json.Marshal(event["message"])
	var message struct {
		Role         string          `json:"role"`
		Content      json.RawMessage `json:"content"`
		StopReason   string          `json:"stopReason"`
		ErrorMessage string          `json:"errorMessage"`
	}
	_ = json.Unmarshal(messageRaw, &message)
	if message.Role != "assistant" {
		if _, _, err := s.loadActiveRunFenced(ctx, fence); err != nil {
			return err
		}
		return nil
	}
	if eventType == "message_start" {
		_, _, err := s.withFencedRunStateTx(ctx, fence, func(tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(string, any) error) (map[string]any, error) {
			// Go 侧真实流式或整步检查点可能已发布本步 message_start / message_end；忽略 Pi 随后镜像 start，避免重复消息。
			if state.PendingPiMessageEndID != "" || (state.ActiveMessageID != "" && state.ActiveMessageStarted) {
				return nil, errNoop
			}
			messageID := state.ActiveMessageID
			if messageID == "" {
				messageID = uuid.NewString()
			}
			state.ActiveMessageID = messageID
			state.ActiveMessageStarted = true
			if err := emit(agentdto.EventMessageStart, agentdto.MessageStartPayload{MessageID: messageID, Role: "assistant"}); err != nil {
				return nil, err
			}
			return nil, nil
		})
		if errors.Is(err, errNoop) {
			return nil
		}
		return err
	}
	// message_end
	text, reasoning, _ := parsePiAssistantContent(message.Content)
	_, _, err := s.withFencedRunStateTx(ctx, fence, func(tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(string, any) error) (map[string]any, error) {
		// 最终消息必须与本次无工具调用的成功模型步匹配。
		if message.StopReason != "stop" || text == "" || strings.TrimSpace(text) != strings.TrimSpace(state.FinalText) {
			state.Suggestions = nil
		}
		if message.StopReason == "error" && strings.TrimSpace(message.ErrorMessage) != "" {
			state.LastErrorCode = "model_step_failed"
			state.LastErrorMessage = message.ErrorMessage
		}
		if text != "" {
			state.FinalText = text
		}
		// 若 HandleModel 已在本步持久化权威 EventMessageEnd，仅吸收 Pi 镜像并同步终态校验，不再重复落库。
		if state.PendingPiMessageEndID != "" {
			state.PendingPiMessageEndID = ""
			state.ActiveMessageID = ""
			state.ActiveMessageStarted = false
			return nil, nil
		}
		messageID := state.ActiveMessageID
		if messageID == "" {
			messageID = uuid.NewString()
		}
		state.ActiveMessageID = ""
		state.ActiveMessageStarted = false
		if err := emit(agentdto.EventMessageEnd, agentdto.MessageEndPayload{MessageID: messageID, Text: text, Reasoning: reasoning}); err != nil {
			return nil, err
		}
		return nil, nil
	})
	return err
}

func (s *Service) handleMessageUpdateEvent(ctx context.Context, fence agentdto.RunLeaseFence, event map[string]any) error {
	assistantEvent, _ := event["assistantMessageEvent"].(map[string]any)
	if assistantEvent == nil {
		_, _, err := s.loadActiveRunFenced(ctx, fence)
		return err
	}
	updateType := stringValue(assistantEvent["type"])
	delta := stringValue(assistantEvent["delta"])
	if delta == "" || (updateType != "text_delta" && updateType != "thinking_delta" && updateType != "reasoning_delta") {
		_, _, err := s.loadActiveRunFenced(ctx, fence)
		return err
	}
	_, state, err := s.loadActiveRunFenced(ctx, fence)
	if err != nil {
		return err
	}
	// HandleModel 已完成流式直推并落库权威 message_end 时，直接忽略迟到的 Pi 镜像 delta。
	if state.PendingPiMessageEndID != "" {
		return nil
	}
	messageID := state.ActiveMessageID
	if messageID == "" || !state.ActiveMessageStarted {
		_, latest, txErr := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, st *runState, emit func(string, any) error) (map[string]any, error) {
			if st.PendingPiMessageEndID != "" {
				return nil, errNoop
			}
			if st.ActiveMessageID == "" {
				st.ActiveMessageID = uuid.NewString()
			}
			if !st.ActiveMessageStarted {
				st.ActiveMessageStarted = true
				if err := emit(agentdto.EventMessageStart, agentdto.MessageStartPayload{MessageID: st.ActiveMessageID, Role: "assistant"}); err != nil {
					return nil, err
				}
			}
			return nil, nil
		})
		if errors.Is(txErr, errNoop) {
			return nil
		}
		if txErr != nil {
			return txErr
		}
		messageID = latest.ActiveMessageID
	}
	deltaKind := "text"
	if updateType == "thinking_delta" || updateType == "reasoning_delta" {
		deltaKind = "reasoning"
	}
	// 热路径临时增量不落 PG 事件表，经 EventBroker 纯内存/PubSub 直推 SSE。
	s.broker.PublishDelta(agentdto.EphemeralDelta{
		RunID:     fence.RunID,
		MessageID: messageID,
		Kind:      deltaKind,
		Delta:     delta,
	})
	return nil
}

func (s *Service) handleContextUsageEvent(ctx context.Context, fence agentdto.RunLeaseFence, rawEvent json.RawMessage) error {
	if _, _, err := s.loadActiveRunFenced(ctx, fence); err != nil {
		return err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(rawEvent, &fields); err != nil {
		return errors.New("context_usage 事件不是合法 JSON 对象")
	}
	rawType, hasType := fields["type"]
	if !hasType {
		return errors.New("context_usage 事件缺少 type")
	}
	var eventType string
	if err := json.Unmarshal(rawType, &eventType); err != nil || eventType != "context_usage" {
		return errors.New("context_usage 事件 type 无效")
	}
	delete(fields, "type")
	payloadRaw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	payload, err := agentservice.DecodeStrictContextUsagePayload(payloadRaw)
	if err != nil {
		return err
	}
	// Pi 只允许上报会话范围估算，禁止自报模型输入、供应商来源或分类。
	if payload.Scope != agentdto.ContextUsageScopeSession {
		return errors.New("Pi 只允许上报 session 范围用量")
	}
	if payload.Scope == agentdto.ContextUsageScopeSession && payload.Source != "" && payload.Source != agentdto.ContextUsageSourcePiEstimate {
		return errors.New("Pi 会话估算来源必须为 pi_estimate")
	}
	_, err = s.appendPureUsageEvent(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, payload)
	return err
}

// invalidateUsageAfterCompaction 在压缩成功后分别使压缩前模型输入与会话估算失效；失败/中止不清理。
func (s *Service) invalidateUsageAfterCompaction(ctx context.Context, runID, owner string, epoch int64) {
	latest, err := s.store.ContextUsagesUpTo(ctx, runID, 1<<62)
	if err != nil {
		return
	}
	for _, record := range latest {
		payload := record.Payload
		switch payload.Scope {
		case agentdto.ContextUsageScopeModelInput:
			if payload.State == agentdto.ContextUsageStateAvailable && payload.Step > 0 && payload.Attempt > 0 {
				_, _ = s.appendPureUsageEvent(ctx, runID, owner, epoch, agentservice.NewModelInputInvalidated(payload.Step, payload.Attempt, "compacted"))
			}
		case agentdto.ContextUsageScopeSession:
			if payload.State == agentdto.ContextUsageStateAvailable {
				_, _ = s.appendPureUsageEvent(ctx, runID, owner, epoch, agentservice.NewSessionInvalidated("compacted"))
			}
		}
	}
}

func recordBridgeDuration(metrics *observability.Metrics, endpoint, result string, started time.Time) {
	if metrics == nil || metrics.AgentBridgeRequests == nil {
		return
	}
	metrics.AgentBridgeRequests.WithLabelValues(endpoint, result).Observe(time.Since(started).Seconds())
}

func (s *Service) metricsIncAgentTool(result, toolName string) {
	if s.metrics != nil && s.metrics.AgentToolCalls != nil {
		label := strings.TrimSpace(toolName)
		if !agentservice.IsAllowedTool(label) {
			label = "unknown"
		}
		s.metrics.AgentToolCalls.WithLabelValues(label, sanitizeMetricLabel(result, "other")).Inc()
	}
}
