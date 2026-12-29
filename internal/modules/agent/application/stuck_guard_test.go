package application

import (
	"encoding/json"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application/stuckguard"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func TestCheckAndFailStuckIdleRun(t *testing.T) {
	runGuard := func(t *testing.T, svc *Service, run *agentdto.AgentRun) bool {
		t.Helper()
		st, err := parseRunState(run.StateJSON)
		if err != nil {
			t.Fatal(err)
		}
		return stuckguard.CheckAndTerminate(t.Context(), stuckguard.CheckInput{
			Run:                 run,
			StateUpdatedAt:      st.UpdatedAt,
			Step:                st.Step,
			HasActiveTasks:      len(st.ActiveTaskIDs) > 0,
			Now:                 time.Now().UTC(),
			Timeout:             svc.cfg.StuckIdleTimeout,
			Logger:              svc.logger,
			LatestEventTime:     svc.store.LatestEventTime,
			HasPending:          svc.store.HasPending,
			HasActiveMediaBatch: svc.store.HasActiveMediaBatchForRun,
			TerminateRun:        svc.failRun,
		})
	}

	t.Run("无在途任务且超过阈值无新事件时即便心跳刷新updated_at仍安全终止", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.cfg.StuckIdleTimeout = 5 * time.Minute
		staleAt := time.Now().UTC().Add(-6 * time.Minute)
		leaseUntil := time.Now().UTC().Add(30 * time.Second)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.Status = agentdto.RunStatusRunning
			run.LeaseOwner = "test-owner"
			run.LeaseEpoch = 1
			run.LeaseExpiresAt = &leaseUntil
			run.UpdatedAt = time.Now().UTC()
			state, err := parseRunState(run.StateJSON)
			if err != nil {
				t.Fatal(err)
			}
			state.UpdatedAt = staleAt
			raw, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			run.StateJSON = string(raw)
		})
		run, found, err := svc.store.GetRun(t.Context(), testRunID)
		if err != nil || !found {
			t.Fatalf("load run failed: found=%v err=%v", found, err)
		}
		if !runGuard(t, svc, run) {
			t.Fatalf("expected stuck idle run to be terminated")
		}
		after, found, err := svc.store.GetRun(t.Context(), testRunID)
		if err != nil || !found {
			t.Fatalf("reload run failed: found=%v err=%v", found, err)
		}
		if after.Status != agentdto.RunStatusFailed || after.ErrorCode != "run_stuck_idle" {
			t.Fatalf("expected failed(run_stuck_idle), got status=%s code=%s", after.Status, after.ErrorCode)
		}
	})

	t.Run("存在在途媒体任务或等待调用时绝不误杀", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			mutate func(run *agentdto.AgentRun, st *runState)
		}{
			{
				name: "active_task_id",
				mutate: func(run *agentdto.AgentRun, st *runState) {
					run.ActiveTaskID = "task-media-1"
					st.ActiveTaskIDs = []string{"task-media-1"}
				},
			},
			{
				name: "waiting_call_id",
				mutate: func(run *agentdto.AgentRun, _ *runState) {
					run.WaitingCallID = "wait-approval-1"
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ports, _, _, _, _, _ := newTestPorts()
				_, svc := newTestService(t, ports)
				svc.cfg.StuckIdleTimeout = 5 * time.Minute
				staleAt := time.Now().UTC().Add(-10 * time.Minute)
				leaseUntil := time.Now().UTC().Add(30 * time.Second)
				insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
					run.Status = agentdto.RunStatusRunning
					run.LeaseOwner = "test-owner"
					run.LeaseEpoch = 1
					run.LeaseExpiresAt = &leaseUntil
					state, err := parseRunState(run.StateJSON)
					if err != nil {
						t.Fatal(err)
					}
					state.UpdatedAt = staleAt
					tc.mutate(run, state)
					raw, err := json.Marshal(state)
					if err != nil {
						t.Fatal(err)
					}
					run.StateJSON = string(raw)
				})
				run, found, err := svc.store.GetRun(t.Context(), testRunID)
				if err != nil || !found {
					t.Fatalf("load run failed: found=%v err=%v", found, err)
				}
				if runGuard(t, svc, run) {
					t.Fatalf("must not terminate run when %s is present", tc.name)
				}
			})
		}
	})

	t.Run("存在活跃批量媒体任务(mediaBatch)时绝不误杀", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.cfg.StuckIdleTimeout = 5 * time.Minute
		staleAt := time.Now().UTC().Add(-10 * time.Minute)
		leaseUntil := time.Now().UTC().Add(30 * time.Second)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.Status = agentdto.RunStatusRunning
			run.LeaseOwner = "test-owner"
			run.LeaseEpoch = 1
			run.LeaseExpiresAt = &leaseUntil
			state, err := parseRunState(run.StateJSON)
			if err != nil {
				t.Fatal(err)
			}
			state.UpdatedAt = staleAt
			raw, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			run.StateJSON = string(raw)
		})
		run, found, err := svc.store.GetRun(t.Context(), testRunID)
		if err != nil || !found {
			t.Fatalf("load run failed: found=%v err=%v", found, err)
		}
		now := time.Now().UTC()
		if err := svc.store.CreateMediaBatchTx(t.Context(), &agentmodel.MediaBatch{
			ID:             "batch-active-1",
			UserID:         run.UserID,
			ProjectID:      run.ProjectID,
			ConversationID: run.ConversationID,
			RunID:          run.ID,
			CallID:         "call-batch-1",
			Mode:           "video",
			Phase:          agentdto.MediaBatchPhaseRunning,
			ItemsJSON:      "[]",
			CreatedAt:      now,
			UpdatedAt:      now,
		}); err != nil {
			t.Fatalf("insert active media batch failed: %v", err)
		}
		if runGuard(t, svc, run) {
			t.Fatalf("must not terminate run while active media batch is running")
		}
	})
}
