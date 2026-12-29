package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	"mfncanvas/internal/modules/agent/application/memory"
	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// memoryStoreAdapter 将 *repository.Store 适配为 memory.Store 窄接口。
type memoryStoreAdapter struct {
	*repository.Store
}

func (a memoryStoreAdapter) Transaction(ctx context.Context, fn func(tx memory.Store) error) error {
	return a.Store.Transaction(ctx, func(tx *repository.Store) error {
		return fn(memoryStoreAdapter{Store: tx})
	})
}

// paymentStoreAdapter 将 *repository.Store 适配为 payment.Store 窄接口，
// 并以事务内 LockRunForEvents + UpdateRunCAS（校验 ok 且冲突有限重试）原子更新 Run 的媒体生成计数。
type paymentStoreAdapter struct {
	*repository.Store
}

func (a paymentStoreAdapter) Transaction(ctx context.Context, fn func(tx payment.Store) error) error {
	return a.Store.Transaction(ctx, func(tx *repository.Store) error {
		return fn(paymentStoreAdapter{Store: tx})
	})
}

var errRunMediaCountCASConflict = errors.New("更新 Run 媒体计数 CAS 冲突")

func (a paymentStoreAdapter) IncrementRunMediaCountTx(ctx context.Context, runID string, deltaTasks, deltaVideoSecs int) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := a.Store.WithOptionalTransaction(ctx, func(tx *repository.Store) error {
			if err := tx.LockRunForEvents(ctx, runID); err != nil {
				return err
			}
			run, found, err := tx.GetRun(ctx, runID)
			if err != nil || !found || run == nil {
				return err
			}
			state, parseErr := parseRunState(run.StateJSON)
			if parseErr != nil {
				return parseErr
			}
			state.GeneratedMediaTasks += deltaTasks
			state.GeneratedVideoSecs += deltaVideoSecs
			updated, updateErr := tx.UpdateRunCAS(ctx, run.ID, run.Revision, map[string]any{
				"state_json": encodeRunState(state),
				"revision":   run.Revision + 1,
				"updated_at": time.Now().UTC(),
			})
			if updateErr != nil {
				return updateErr
			}
			if !updated {
				return errRunMediaCountCASConflict
			}
			return nil
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, errRunMediaCountCASConflict) {
			return err
		}
	}
	return errRunMediaCountCASConflict
}

// waitingStoreAdapter 仅包装 *repository.Store 实现 waiting.Store 窄接口，彻底杜绝反向持有 *Service。
type waitingStoreAdapter struct {
	*repository.Store
}

func (a waitingStoreAdapter) Transaction(ctx context.Context, fn func(tx waiting.Store) error) error {
	return a.Store.Transaction(ctx, func(tx *repository.Store) error {
		return fn(waitingStoreAdapter{Store: tx})
	})
}

func (a waitingStoreAdapter) CancelRunOnWaitingExpiredTx(
	ctx context.Context,
	runID string,
	w *agentmodel.WaitingCall,
	deferredCode, errorCode, message string,
	now time.Time,
) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	run, found, err := a.Store.GetRun(ctx, runID)
	if err != nil || !found || run == nil {
		return false, err
	}
	if !agentservice.IsWaitingStatus(run.Status) || run.WaitingCallID != w.ID {
		return false, nil
	}
	emit := func(kind string, payload any) error {
		return appendRunEventAtTx(ctx, a.Store, runID, kind, payload, now)
	}
	if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
		return false, err
	}
	if _, err := projectWaitingDeferredTx(ctx, a.Store, runID, w, deferredCode, message, "", emit, now); err != nil {
		return false, err
	}
	if err := closeRunWaitsAndToolsTx(ctx, a.Store, runID, "waiting_expired", now, emit); err != nil {
		return false, err
	}
	if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{
		Status:    agentdto.RunStatusCancelled,
		Revision:  run.Revision + 1,
		ErrorCode: errorCode,
		Error:     message,
	}); err != nil {
		return false, err
	}
	if err := emit(agentdto.EventRunCancelled, agentdto.RunErrorPayload{
		Code:  errorCode,
		Error: message,
	}); err != nil {
		return false, err
	}
	updates := map[string]any{
		"status":                 agentdto.RunStatusCancelled,
		"error_code":             errorCode,
		"error":                  message,
		"completed_at":           now,
		"active_task_id":         "",
		"lease_owner":            "",
		"lease_expires_at":       nil,
		"waiting_call_id":        "",
		"resume_waiting_call_id": "",
		"resume_epoch":           int64(0),
		"revision":               run.Revision + 1,
		"updated_at":             now,
	}
	if state, parseErr := parseRunState(run.StateJSON); parseErr == nil && state != nil {
		state.ActiveTaskIDs = nil
		updates["state_json"] = encodeRunState(state)
	}
	updated, err := a.Store.UpdateRunCAS(ctx, run.ID, run.Revision, updates)
	return updated, err
}

func (a waitingStoreAdapter) ProjectWaitingDeferredTx(
	ctx context.Context,
	runID string,
	w *agentmodel.WaitingCall,
	deferredCode, message string,
	now time.Time,
) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	emit := func(kind string, payload any) error {
		return appendRunEventAtTx(ctx, a.Store, runID, kind, payload, now)
	}
	_, err := projectWaitingDeferredTx(ctx, a.Store, runID, w, deferredCode, message, "", emit, now)
	return err
}

func appendRunEventTx(ctx context.Context, tx *repository.Store, runID, kind string, payload any) error {
	return appendRunEventAtTx(ctx, tx, runID, kind, payload, time.Now().UTC())
}

func appendRunEventAtTx(ctx context.Context, tx *repository.Store, runID, kind string, payload any, now time.Time) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	seq, err := tx.LatestEventSequence(ctx, runID)
	if err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return tx.AppendEvent(ctx, &agentdto.AgentRunEvent{
		RunID:       runID,
		Sequence:    seq + 1,
		Kind:        agentservice.NormalizeEventKind(kind),
		PayloadJSON: string(agentservice.SanitizeEventPayload(raw)),
		CreatedAt:   now,
	})
}

var (
	_ memory.Store     = memoryStoreAdapter{}
	_ payment.Store    = paymentStoreAdapter{}
	_ waiting.Store    = waitingStoreAdapter{}
	_ mediabatch.Store = (*repository.Store)(nil)
)
