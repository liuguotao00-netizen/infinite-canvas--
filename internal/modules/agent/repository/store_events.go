package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// LockRunForEvents 在事件取号前以 FOR UPDATE 锁定 Run 行，保证并发事件序列严格单调。
func (s *Store) LockRunForEvents(ctx context.Context, runID string) error {
	var row struct{ ID string }
	return s.db.WithContext(ctx).Raw("SELECT id FROM agent_runs WHERE id = ? FOR UPDATE", strings.TrimSpace(runID)).Scan(&row).Error
}

func (s *Store) NextEventSequence(ctx context.Context, runID string) (int64, error) {
	if err := s.LockRunForEvents(ctx, runID); err != nil {
		return 0, err
	}
	maxSeq, err := s.LatestEventSequence(ctx, runID)
	if err != nil {
		return 0, err
	}
	return maxSeq + 1, nil
}

// ContextUsagesUpTo 读取给定水位内每个范围最近一次 context_usage 记录（包含失效记录），
// 按 sequence 倒序分批扫描，找到两个范围即停止，不加载历史正文或 Pi JSONL。
// 某范围最新记录损坏时不回退到更老的值。
func (s *Store) ContextUsagesUpTo(ctx context.Context, runID string, maxSeq int64) ([]agentdto.RunContextUsageProjection, error) {
	runID = strings.TrimSpace(runID)
	seen := map[string]bool{}
	out := make([]agentdto.RunContextUsageProjection, 0, 2)
	before := maxSeq + 1
	for len(seen) < 2 {
		query := s.db.WithContext(ctx).
			Where("run_id = ? AND kind = ? AND sequence <= ? AND sequence < ?", runID, agentdto.EventContextUsage, maxSeq, before)
		var events []agentmodel.AgentRunEvent
		if err := query.Order("sequence DESC").Limit(20).Find(&events).Error; err != nil {
			return nil, err
		}
		if len(events) == 0 {
			break
		}
		for _, event := range events {
			before = event.Sequence
			var scopeProbe struct {
				Scope string `json:"scope"`
			}
			if json.Unmarshal([]byte(event.PayloadJSON), &scopeProbe) != nil {
				continue
			}
			if scopeProbe.Scope != agentdto.ContextUsageScopeModelInput && scopeProbe.Scope != agentdto.ContextUsageScopeSession {
				continue
			}
			if seen[scopeProbe.Scope] {
				continue
			}
			seen[scopeProbe.Scope] = true
			var payload agentdto.ContextUsagePayload
			if json.Unmarshal([]byte(event.PayloadJSON), &payload) != nil {
				continue
			}
			if payload.Scope != scopeProbe.Scope || payload.SchemaVersion != agentdto.ContextUsageSchemaVersion {
				continue
			}
			if payload.State != agentdto.ContextUsageStateAvailable && payload.State != agentdto.ContextUsageStateInvalidated {
				continue
			}
			out = append(out, agentdto.RunContextUsageProjection{Sequence: event.Sequence, Payload: payload})
		}
		if len(events) < 20 {
			break
		}
	}
	return out, nil
}

func (s *Store) AppendEvent(ctx context.Context, event *agentdto.AgentRunEvent) error {
	return s.db.WithContext(ctx).Create((*agentmodel.AgentRunEvent)(event)).Error
}

// LatestEventSequence 返回当前已持久化的最大事件序号（无事件时为 0）。
func (s *Store) LatestEventSequence(ctx context.Context, runID string) (int64, error) {
	var maxSeq int64
	err := s.db.WithContext(ctx).Model(&agentmodel.AgentRunEvent{}).
		Select("COALESCE(MAX(sequence), 0)").Where("run_id = ?", strings.TrimSpace(runID)).Scan(&maxSeq).Error
	if err != nil {
		return 0, err
	}
	return maxSeq, nil
}

// LatestEventTime 返回该 Run 最新持久化事件的创建时间（无事件时返回 zero, false, nil），供静默卡死守卫判定无进展时长。
func (s *Store) LatestEventTime(ctx context.Context, runID string) (time.Time, bool, error) {
	var row struct {
		CreatedAt time.Time
	}
	err := s.db.WithContext(ctx).Model(&agentmodel.AgentRunEvent{}).
		Select("created_at").
		Where("run_id = ?", strings.TrimSpace(runID)).
		Order("sequence DESC").
		Limit(1).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return row.CreatedAt, true, nil
}

func (s *Store) ListEventsAfter(ctx context.Context, runID string, after int64, limit int) ([]agentdto.AgentRunEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	var events []agentmodel.AgentRunEvent
	err := s.db.WithContext(ctx).
		Where("run_id = ? AND sequence > ?", strings.TrimSpace(runID), after).
		Order("sequence ASC").Limit(limit).Find(&events).Error
	return runEventsToDTO(events), err
}

func (s *Store) GetToolCall(ctx context.Context, runID, callID string) (*agentdto.AgentToolCall, bool, error) {
	var call agentmodel.AgentToolCall
	err := s.db.WithContext(ctx).Where("run_id = ? AND call_id = ?", strings.TrimSpace(runID), strings.TrimSpace(callID)).First(&call).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := agentdto.AgentToolCall(call)
	return &out, true, nil
}

// CreateToolCall 原子占位；唯一约束冲突时返回 false 表示已有同 callId 的调用。
func (s *Store) CreateToolCall(ctx context.Context, call *agentdto.AgentToolCall) (bool, error) {
	res := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create((*agentmodel.AgentToolCall)(call))
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return false, nil
		}
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// UpdateToolCallResult 保留 running→终态 的条件 CAS 语义；新代码统一使用 UpdateToolCallTerminal。
func (s *Store) UpdateToolCallResult(ctx context.Context, runID, callID, status, resultJSON string, epoch int64) error {
	query := s.db.WithContext(ctx).Model(&agentmodel.AgentToolCall{}).
		Where("run_id = ? AND call_id = ? AND status = ?", strings.TrimSpace(runID), strings.TrimSpace(callID), agentdto.ToolStatusRunning)
	if status == agentdto.ToolStatusInterrupted {
		query = query.Where("lease_epoch < ?", epoch)
	} else {
		query = query.Where("lease_epoch = ?", epoch)
	}
	result := query.Updates(map[string]any{"status": status, "result_json": resultJSON, "lease_epoch": epoch, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateToolCallPending 把 running 调用条件转入非终态等待/待核对；不产生终态事件。
func (s *Store) UpdateToolCallPending(ctx context.Context, runID, callID, waitingCallID, resultJSON string, epoch int64) (bool, error) {
	updates := map[string]any{
		"status": agentdto.ToolStatusPending, "result_json": resultJSON,
		"updated_at": time.Now().UTC(),
	}
	if strings.TrimSpace(waitingCallID) != "" {
		updates["waiting_call_id"] = waitingCallID
	}
	res := s.db.WithContext(ctx).Model(&agentmodel.AgentToolCall{}).
		Where("run_id = ? AND call_id = ? AND status IN ? AND (status <> ? OR lease_epoch = ?)",
			strings.TrimSpace(runID), strings.TrimSpace(callID),
			[]string{agentdto.ToolStatusRunning, agentdto.ToolStatusPending}, agentdto.ToolStatusRunning, epoch).
		Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// UpdateToolCallTerminal 从 running/pending/interrupted 条件进入 completed/failed/deferred；
// running 必须匹配当前 lease epoch，pending（等待中）允许确认消费后收尾。冲突方返回 false 读已有结果。
func (s *Store) UpdateToolCallTerminal(ctx context.Context, runID, callID, status, outcome, errorClass, resultJSON string, epoch int64) (bool, error) {
	if status != agentdto.ToolStatusCompleted && status != agentdto.ToolStatusFailed && status != agentdto.ToolStatusDeferred {
		return false, errors.New("工具终态无效")
	}
	res := s.db.WithContext(ctx).Model(&agentmodel.AgentToolCall{}).
		Where("run_id = ? AND call_id = ? AND status IN ? AND (status <> ? OR lease_epoch = ?)",
			strings.TrimSpace(runID), strings.TrimSpace(callID),
			[]string{agentdto.ToolStatusRunning, agentdto.ToolStatusPending, agentdto.ToolStatusInterrupted},
			agentdto.ToolStatusRunning, epoch).
		Updates(map[string]any{
			"status": status, "outcome": outcome, "error_class": errorClass,
			"result_json": resultJSON, "lease_epoch": epoch, "updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// MarkToolCallInterrupted 将失租时仍在 running 的调用标为非终态 pending（interrupted），允许新租约基于真实回执核对。
func (s *Store) MarkToolCallInterrupted(ctx context.Context, runID, callID, resultJSON string, epoch int64) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.AgentToolCall{}).
		Where("run_id = ? AND call_id = ? AND status = ? AND lease_epoch < ?", strings.TrimSpace(runID), strings.TrimSpace(callID), agentdto.ToolStatusRunning, epoch).
		Updates(map[string]any{
			"status": agentdto.ToolStatusPending, "outcome": "", "error_class": agentdto.ErrorClassStateConflict,
			"result_json": resultJSON, "lease_epoch": epoch, "updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) ListToolCallsByRun(ctx context.Context, runID string) ([]agentdto.AgentToolCall, error) {
	var calls []agentmodel.AgentToolCall
	err := s.db.WithContext(ctx).Where("run_id = ?", strings.TrimSpace(runID)).Order("created_at ASC, id ASC").Limit(500).Find(&calls).Error
	return toolCallsToDTO(calls), err
}
