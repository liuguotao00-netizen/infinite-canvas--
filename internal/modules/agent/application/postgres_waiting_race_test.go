package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
)

// openAgentPostgresTestDSN 在 TEST_DATABASE_DSN 指向的 PostgreSQL 上创建隔离 schema（测试结束 DROP CASCADE），
// 返回指向该隔离 schema 的连接串；未设置 TEST_DATABASE_DSN 时 skip。
func openAgentPostgresTestDSN(t *testing.T) string {
	t.Helper()
	baseDSN := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if baseDSN == "" {
		if os.Getenv("CI") == "true" {
			t.Fatalf("CI 环境下 TEST_DATABASE_DSN 未设置，禁止跳过 PostgreSQL 隔离 schema 并发测试")
		}
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 隔离 schema 并发测试")
	}
	previousDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	previousKey := config.Cfg.DataEncryptKey
	if strings.TrimSpace(previousKey) == "" {
		config.Cfg.DataEncryptKey = "mfncanvas-waiting-race-test-key"
	}
	t.Cleanup(func() {
		config.Cfg.DataDir = previousDataDir
		config.Cfg.DataEncryptKey = previousKey
	})
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	adminConn, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	schemaName := "agent_waiting_race_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminConn.Exec(ctx, `CREATE SCHEMA "`+schemaName+`"`); err != nil {
		_ = adminConn.Close(ctx)
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = adminConn.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS "`+schemaName+`" CASCADE`)
		_ = adminConn.Close(cleanupCtx)
	})
	dsn, err := postgresTestDSN(baseDSN, schemaName)
	if err != nil {
		t.Fatal(err)
	}
	return dsn
}

func openAgentPostgresTestHandle(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := database.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open postgres handle: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db
}

func newAgentPostgresTestService(t *testing.T, db *gorm.DB, instanceID string, ports Ports) *Service {
	t.Helper()
	svc := NewService(db, ports, Config{
		InstanceID: instanceID, LeaseTTL: 10 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Hour, CleanupInterval: time.Hour, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, nil, nil)
	// 禁用自动调度/恢复，聚焦多连接并发下的等待过期/回答/恢复 CAS；不影响既有状态机入口。
	svc.closed.Store(true)
	return svc
}

func waitAgentPGError(t *testing.T, ch <-chan error, label string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal(label)
		return nil
	}
}

func waitAgentPGDone(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatal(label)
	}
}

func isAgentWaitingConflict(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Reason == "idempotency_key_conflict"
}

// TestPostgresWaitingExpireAndAnswerRace 验证 PostgreSQL 多连接多实例下 API 等待调用“回答”与“过期扫描”同时竞争：
// 每轮只有一个有效结果（ready 或 expired），不存在既回答又过期/半状态；输者不消费、不写终态、不唤醒；
// 旧租约迟到写入不能覆写终态。
func TestPostgresWaitingExpireAndAnswerRace(t *testing.T) {
	dsn := openAgentPostgresTestDSN(t)
	db1 := openAgentPostgresTestHandle(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := database.Up(ctx, db1); err != nil {
		t.Fatalf("migrate postgres schema: %v", err)
	}
	db2 := openAgentPostgresTestHandle(t, dsn)
	ports, _, _, _, media, _ := newTestPorts()
	svc1 := newAgentPostgresTestService(t, db1, "pg-waiting-instance-1", ports)
	svc2 := newAgentPostgresTestService(t, db2, "pg-waiting-instance-2", ports)

	var answeredRounds, expiredRounds int
	for round := 0; round < 6; round++ {
		runID := fmt.Sprintf("run-pg-race-%02d", round)
		conversation := fmt.Sprintf("c-pg-race-%02d", round)
		callID := fmt.Sprintf("call-pg-race-%02d", round)
		insertActiveRun(t, svc1, func(run *agentdto.AgentRun) {
			run.ID = runID
			run.IdempotencyKey = "idem-" + runID
			run.ConversationID = conversation
		})
		resp, err := svc1.HandleTool(ctx, testFence(runID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: runID, CallID: callID, Name: "present_choices",
			Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"color","label":"颜色","kind":"single","options":["蓝色","红色"]}]}`),
		})
		if err != nil || resp.Details["waitingCallId"] == "" {
			t.Fatalf("创建 API 等待调用失败: %+v err=%v", resp, err)
		}
		if err := svc1.completeRun(runID, "owner-1", 1); err != nil {
			t.Fatalf("park waiting run: %v", err)
		}
		work, err := svc1.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: conversation}, "read")
		if err != nil || work.Form == nil || work.Waiting == nil {
			t.Fatalf("读取等待状态失败: %+v err=%v", work, err)
		}
		// 等待行到期时间设为未来（回答侧认为有效），过期扫描显式使用更晚时间（认为已到期），形成纯并发 CAS 竞争。
		future := time.Now().UTC().Add(30 * time.Second).UTC()
		if err := db1.Model(&agentmodel.WaitingCall{}).Where("id = ?", work.Waiting.ID).Update("expires_at", future).Error; err != nil {
			t.Fatal(err)
		}
		waitingSnapshot, found, err := svc2.store.GetWaitingCallByID(ctx, work.Waiting.ID)
		if err != nil || !found {
			t.Fatalf("read waiting by id: found=%v err=%v", found, err)
		}
		expireNow := time.Now().UTC().Add(time.Minute)
		answer := agentdto.WorkRequest{
			Project: "p1", Conversation: conversation, Version: work.Version,
			WaitingCallID: work.Waiting.ID, FormID: work.Form.ID, FormVersion: work.Form.Version,
			Answers: map[string]json.RawMessage{"color": json.RawMessage(`"蓝色"`)},
		}
		var answerErr error
		if round == 0 {
			// 确定性顺序：先回答成功，再迟到的过期处理不得覆盖 ready。
			_, answerErr = svc1.ConversationWork(ctx, "u1", answer, "answer")
			svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
		} else if round == 1 {
			// 确定性顺序：先过期取消，再迟到的回答必须冲突。
			svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
			_, answerErr = svc1.ConversationWork(ctx, "u1", answer, "answer")
		} else {
			start := make(chan struct{})
			answerErrCh := make(chan error, 1)
			expireDone := make(chan struct{})
			go func() {
				<-start
				_, err := svc1.ConversationWork(ctx, "u1", answer, "answer")
				answerErrCh <- err
			}()
			go func() {
				<-start
				svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
				close(expireDone)
			}()
			close(start)
			answerErr = waitAgentPGError(t, answerErrCh, "回答事务未完成（可能死锁）")
			waitAgentPGDone(t, expireDone, "过期事务未完成（可能死锁）")
		}

		waiting, found, err := svc1.store.GetWaitingCallByID(ctx, work.Waiting.ID)
		if err != nil || !found {
			t.Fatalf("reload waiting: found=%v err=%v", found, err)
		}
		run, found, err := svc1.store.GetRun(ctx, runID)
		if err != nil || !found {
			t.Fatalf("reload run: found=%v err=%v", found, err)
		}
		switch waiting.Status {
		case agentdto.WaitingCallStatusReady:
			answeredRounds++
			if answerErr != nil {
				t.Fatalf("等待已 ready 但回答失败: waiting=%+v run=%+v err=%v", waiting, run, answerErr)
			}
			if run.Status != agentdto.RunStatusQueued || run.WaitingCallID != waiting.ID {
				t.Fatalf("回答成功后 Run 应转 queued 并保持等待指针: run=%+v", run)
			}
			// 过期落后者不得取消已 ready 的运行或覆盖等待状态。
			svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
			reloadedWaiting, _, _ := svc1.store.GetWaitingCallByID(ctx, work.Waiting.ID)
			reloadedRun, _, _ := svc1.store.GetRun(ctx, runID)
			if reloadedWaiting.Status != agentdto.WaitingCallStatusReady || reloadedRun.Status == agentdto.RunStatusCancelled {
				t.Fatalf("迟到的过期处理改写了已回答等待: waiting=%+v run=%+v", reloadedWaiting, reloadedRun)
			}
			// 同答重放幂等返回，不推进版本、不重复唤醒。
			replay, replayErr := svc1.ConversationWork(ctx, "u1", answer, "answer")
			if replayErr != nil || replay.Form == nil || replay.Form.State != "answered" {
				t.Fatalf("同答重放应幂等: %+v err=%v", replay, replayErr)
			}
		case agentdto.WaitingCallStatusExpired:
			expiredRounds++
			if answerErr == nil {
				t.Fatalf("等待已过期但回答仍成功: waiting=%+v run=%+v", waiting, run)
			}
			if !isAgentWaitingConflict(answerErr) {
				t.Fatalf("过期后的回答应返回冲突, got %v", answerErr)
			}
			if run.Status != agentdto.RunStatusCancelled || run.ErrorCode != "waiting_input_expired" || run.WaitingCallID != "" {
				t.Fatalf("过期后 Run 必须取消并清空等待指针: run=%+v", run)
			}
			if ok, err := svc1.store.MarkWaitingCallReady(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, `{}`, time.Now().UTC()); err != nil || ok {
				t.Fatalf("过期等待不得重新 ready: ok=%v err=%v", ok, err)
			}
			if ok, err := svc1.store.ClaimWaitingCallResume(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, 1, time.Now().UTC()); err != nil || ok {
				t.Fatalf("过期等待不得被恢复领取: ok=%v err=%v", ok, err)
			}
		default:
			t.Fatalf("竞态后等待状态非法: %+v (answerErr=%v run=%+v)", waiting, answerErr, run)
		}
		// 旧租约迟到写入不能改写终态。
		if err := svc1.failRun(runID, "stale-owner", 99, "late_terminal", "迟到终态"); !errors.Is(err, ErrStaleLease) && !errors.Is(err, ErrRunClosed) {
			t.Fatalf("旧租约写入必须拒绝: %v", err)
		}
		finalRun, _, err := svc1.store.GetRun(ctx, runID)
		if err != nil {
			t.Fatal(err)
		}
		if finalRun.Status != run.Status || finalRun.ErrorCode != run.ErrorCode {
			t.Fatalf("旧租约迟到写入改写了终态: before=%+v after=%+v", run, finalRun)
		}
	}
	if answeredRounds == 0 || expiredRounds == 0 {
		t.Fatalf("并发竞争未覆盖两种有效结果: answered=%d expired=%d", answeredRounds, expiredRounds)
	}
	if len(media.requests) != 0 {
		t.Fatalf("等待竞争不得创建付费任务: %d", len(media.requests))
	}
}

// TestPostgresCodexWaitingAnswerExpireAndResumeRace 验证 PostgreSQL 多实例下外部等待调用的回答/过期竞争与 Codex
// 恢复权竞争：回答与过期只能有一个有效结果；并发 claim 只有一个拿到恢复载荷；旧 epoch 的 complete/release
// 不能写入终态或改回可重试；过期后迟到回答与 claim 均被拒绝。
func TestPostgresCodexWaitingAnswerExpireAndResumeRace(t *testing.T) {
	dsn := openAgentPostgresTestDSN(t)
	db1 := openAgentPostgresTestHandle(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := database.Up(ctx, db1); err != nil {
		t.Fatalf("migrate postgres schema: %v", err)
	}
	db2 := openAgentPostgresTestHandle(t, dsn)
	ports, _, _, _, media, _ := newTestPorts()
	svc1 := newAgentPostgresTestService(t, db1, "pg-external-instance-1", ports)
	svc2 := newAgentPostgresTestService(t, db2, "pg-external-instance-2", ports)

	var answeredRounds, expiredRounds int
	for round := 0; round < 4; round++ {
		conversation := fmt.Sprintf("c-ext-pg-%02d", round)
		proposal := agentdto.WorkRequest{
			Project: "p1", Conversation: conversation, Version: 0, Runtime: "external",
			Execution: "assistant-pg", CallID: fmt.Sprintf("call-ext-pg-%02d", round),
			Fields: []agentdto.WorkField{{ID: "ok", Label: "确认", Kind: "single", Options: []string{"继续", "取消"}}},
		}
		form, err := svc1.ConversationWork(ctx, "u1", proposal, "propose")
		if err != nil || form.Form == nil || form.Waiting == nil {
			t.Fatalf("创建外部等待调用失败: %+v err=%v", form, err)
		}
		future := time.Now().UTC().Add(30 * time.Second).UTC()
		if err := db1.Model(&agentmodel.WaitingCall{}).Where("id = ?", form.Waiting.ID).Update("expires_at", future).Error; err != nil {
			t.Fatal(err)
		}
		waitingSnapshot, found, err := svc2.store.GetWaitingCallByID(ctx, form.Waiting.ID)
		if err != nil || !found {
			t.Fatalf("read external waiting: found=%v err=%v", found, err)
		}
		expireNow := time.Now().UTC().Add(time.Minute)
		answer := agentdto.WorkRequest{
			Project: "p1", Conversation: conversation, Version: form.Version,
			WaitingCallID: form.Waiting.ID, FormID: form.Form.ID, FormVersion: form.Form.Version,
			Answers: map[string]json.RawMessage{"ok": json.RawMessage(`"继续"`)},
		}
		var answerErr error
		if round == 0 {
			// 确定性顺序：先回答成功，再迟到的过期处理不得覆盖 ready。
			_, answerErr = svc1.ConversationWork(ctx, "u1", answer, "answer")
			svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
		} else if round == 1 {
			// 确定性顺序：先过期关闭，再迟到的回答必须冲突。
			svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
			_, answerErr = svc1.ConversationWork(ctx, "u1", answer, "answer")
		} else {
			start := make(chan struct{})
			answerErrCh := make(chan error, 1)
			expireDone := make(chan struct{})
			go func() {
				<-start
				_, err := svc1.ConversationWork(ctx, "u1", answer, "answer")
				answerErrCh <- err
			}()
			go func() {
				<-start
				svc2.waitingEng.ExpireWaitingCall(ctx, waitingSnapshot, expireNow)
				close(expireDone)
			}()
			close(start)
			answerErr = waitAgentPGError(t, answerErrCh, "外部回答未完成（可能死锁）")
			waitAgentPGDone(t, expireDone, "外部过期未完成（可能死锁）")
		}

		waiting, found, err := svc1.store.GetWaitingCallByID(ctx, form.Waiting.ID)
		if err != nil || !found {
			t.Fatalf("reload external waiting: found=%v err=%v", found, err)
		}
		scope := agentdto.WorkResumeRequest{Project: "p1", Conversation: conversation, WaitingCallID: waiting.ID}
		switch waiting.Status {
		case agentdto.WaitingCallStatusReady:
			answeredRounds++
			if answerErr != nil {
				t.Fatalf("外部等待 ready 但回答失败: waiting=%+v err=%v", waiting, answerErr)
			}
			// 并发 claim：多个实例/连接同时领取恢复权，只有一个拿到真实恢复载荷与新 epoch。
			claimScope := scope
			claimScope.Action = "claim"
			var wg sync.WaitGroup
			claimStart := make(chan struct{})
			results := make(chan agentdto.WorkSnapshot, 4)
			errs := make(chan error, 4)
			for i := range 4 {
				target := svc1
				if i%2 == 1 {
					target = svc2
				}
				wg.Add(1)
				go func(target *Service) {
					defer wg.Done()
					<-claimStart
					snap, err := target.ResumeWorkWaiting(ctx, "u1", claimScope)
					if err != nil {
						errs <- err
						return
					}
					results <- snap
				}(target)
			}
			close(claimStart)
			wg.Wait()
			close(results)
			close(errs)
			for err := range errs {
				t.Fatalf("并发 claim 返回错误: %v", err)
			}
			var claimedEpoch int64
			claimedCount := 0
			for snap := range results {
				if snap.Waiting != nil && snap.Waiting.Resume != nil {
					claimedCount++
					claimedEpoch = snap.Waiting.ResumeEpoch
				}
			}
			if claimedCount != 1 || claimedEpoch <= 0 {
				t.Fatalf("并发 claim 必须只有一个拿到恢复载荷: claimed=%d epoch=%d", claimedCount, claimedEpoch)
			}
			// 模拟旧恢复租约过期后再被新领取：epoch 递增，旧 epoch 的 complete/release 不得改写新状态。
			staleAt := time.Now().UTC().Add(-2 * time.Minute)
			if err := db1.Model(&agentmodel.WaitingCall{}).Where("id = ?", waiting.ID).Update("updated_at", staleAt).Error; err != nil {
				t.Fatal(err)
			}
			secondClaim, err := svc2.ResumeWorkWaiting(ctx, "u1", claimScope)
			if err != nil || secondClaim.Waiting == nil || secondClaim.Waiting.Resume == nil || secondClaim.Waiting.ResumeEpoch <= claimedEpoch {
				t.Fatalf("旧恢复租约超时后应可由新 epoch 接管: snap=%+v err=%v", secondClaim, err)
			}
			newEpoch := secondClaim.Waiting.ResumeEpoch
			// 旧 epoch complete 必须冲突且不写终态。
			oldComplete := scope
			oldComplete.Action = "complete"
			oldComplete.ResumeEpoch = claimedEpoch
			if _, err := svc1.ResumeWorkWaiting(ctx, "u1", oldComplete); err == nil {
				t.Fatal("旧 epoch complete 必须被拒绝")
			}
			current, _, _ := svc1.store.GetWaitingCallByID(ctx, waiting.ID)
			if current.Status != agentdto.WaitingCallStatusResuming || current.ResumeEpoch != newEpoch {
				t.Fatalf("旧 epoch complete 不得写终态或改 epoch: %+v", current)
			}
			// 旧 epoch release 不得把新领取退回 ready。
			oldRelease := scope
			oldRelease.Action = "release"
			oldRelease.ResumeEpoch = claimedEpoch
			if _, err := svc1.ResumeWorkWaiting(ctx, "u1", oldRelease); err != nil {
				t.Fatalf("旧 epoch release 应按无操作返回: %v", err)
			}
			current, _, _ = svc1.store.GetWaitingCallByID(ctx, waiting.ID)
			if current.Status != agentdto.WaitingCallStatusResuming || current.ResumeEpoch != newEpoch {
				t.Fatalf("旧 epoch release 改写了新领取状态: %+v", current)
			}
			// 并发 complete 同一 epoch：只有一个 CAS 真正转 resumed，最终只能 resumed 一次且 epoch 保持不变。
			completeScope := scope
			completeScope.Action = "complete"
			completeScope.ResumeEpoch = newEpoch
			var wgComplete sync.WaitGroup
			completeStart := make(chan struct{})
			completeErrs := make(chan error, 4)
			for i := range 4 {
				target := svc1
				if i%2 == 1 {
					target = svc2
				}
				wgComplete.Add(1)
				go func(target *Service) {
					defer wgComplete.Done()
					<-completeStart
					if _, err := target.ResumeWorkWaiting(ctx, "u1", completeScope); err != nil {
						completeErrs <- err
					}
				}(target)
			}
			close(completeStart)
			wgComplete.Wait()
			close(completeErrs)
			for err := range completeErrs {
				t.Fatalf("并发 complete 返回错误: %v", err)
			}
			final, _, _ := svc1.store.GetWaitingCallByID(ctx, waiting.ID)
			if final.Status != agentdto.WaitingCallStatusResumed || final.ResumeEpoch != newEpoch {
				t.Fatalf("并发 complete 后状态异常: %+v", final)
			}
		case agentdto.WaitingCallStatusExpired:
			expiredRounds++
			if answerErr == nil {
				t.Fatalf("外部等待已过期但回答仍成功: %+v", waiting)
			}
			if !isAgentWaitingConflict(answerErr) {
				t.Fatalf("过期后外部回答应返回冲突, got %v", answerErr)
			}
			claimScope := scope
			claimScope.Action = "claim"
			snap, err := svc1.ResumeWorkWaiting(ctx, "u1", claimScope)
			if err != nil {
				t.Fatalf("过期后 claim 应无载荷返回而不是错误: %v", err)
			}
			if snap.Waiting != nil && snap.Waiting.Resume != nil {
				t.Fatalf("过期等待不得下发恢复载荷: %+v", snap.Waiting)
			}
		default:
			t.Fatalf("外部等待竞态状态非法: %+v (answerErr=%v)", waiting, answerErr)
		}
	}
	if answeredRounds == 0 || expiredRounds == 0 {
		t.Fatalf("并发竞争未覆盖两种有效结果: answered=%d expired=%d", answeredRounds, expiredRounds)
	}
	if len(media.requests) != 0 {
		t.Fatalf("外部等待竞争不得创建付费任务: %d", len(media.requests))
	}
}

// TestPostgresConcurrentWaitingExpireScansSingleTerminalWrite 验证多个实例并发执行过期扫描时，
// 同一已到期等待只产生一次过期关闭/终态事件，不重复取消、不重复写终态；后续扫描幂等。
func TestPostgresConcurrentWaitingExpireScansSingleTerminalWrite(t *testing.T) {
	dsn := openAgentPostgresTestDSN(t)
	db1 := openAgentPostgresTestHandle(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := database.Up(ctx, db1); err != nil {
		t.Fatalf("migrate postgres schema: %v", err)
	}
	db2 := openAgentPostgresTestHandle(t, dsn)
	ports, _, _, _, media, _ := newTestPorts()
	svc1 := newAgentPostgresTestService(t, db1, "pg-expire-instance-1", ports)
	svc2 := newAgentPostgresTestService(t, db2, "pg-expire-instance-2", ports)
	runID := "run-pg-expire-scan"
	conversation := "c-pg-expire-scan"
	insertActiveRun(t, svc1, func(run *agentdto.AgentRun) {
		run.ID = runID
		run.IdempotencyKey = "idem-" + runID
		run.ConversationID = conversation
	})
	resp, err := svc1.HandleTool(ctx, testFence(runID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: runID, CallID: "call-pg-expire-scan", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"size","label":"尺寸","kind":"single","options":["1:1","16:9"]}]}`),
	})
	if err != nil || resp.Details["waitingCallId"] == "" {
		t.Fatalf("创建等待失败: %+v err=%v", resp, err)
	}
	if err := svc1.completeRun(runID, "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	work, err := svc1.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: conversation}, "read")
	if err != nil || work.Waiting == nil {
		t.Fatalf("读取等待失败: %+v err=%v", work, err)
	}
	expiredAt := time.Now().UTC().Add(-time.Minute)
	if err := db1.Model(&agentmodel.WaitingCall{}).Where("id = ?", work.Waiting.ID).Update("expires_at", expiredAt).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 4 {
		target := svc1
		if i%2 == 1 {
			target = svc2
		}
		wg.Add(1)
		go func(target *Service) {
			defer wg.Done()
			<-start
			target.reconcileWaitingAfterAnswer(ctx)
		}(target)
	}
	close(start)
	wg.Wait()

	waiting, found, err := svc1.store.GetWaitingCallByID(ctx, work.Waiting.ID)
	if err != nil || !found || waiting.Status != agentdto.WaitingCallStatusExpired {
		t.Fatalf("并发扫描后等待必须过期: %+v found=%v err=%v", waiting, found, err)
	}
	run, found, err := svc1.store.GetRun(ctx, runID)
	if err != nil || !found || run.Status != agentdto.RunStatusCancelled || run.ErrorCode != "waiting_input_expired" {
		t.Fatalf("并发扫描后 Run 必须取消且错误码正确: %+v found=%v err=%v", run, found, err)
	}
	events, err := svc1.store.ListEventsAfter(ctx, runID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	cancelledEvents, waitingExpiredEvents := 0, 0
	for _, event := range events {
		switch event.Kind {
		case agentdto.EventRunCancelled:
			cancelledEvents++
		case agentdto.EventWaitingCall:
			if strings.Contains(event.PayloadJSON, agentdto.WaitingCallStatusExpired) {
				waitingExpiredEvents++
			}
		}
	}
	if cancelledEvents != 1 || waitingExpiredEvents != 1 {
		t.Fatalf("并发过期扫描必须只写一次终态事件: cancelled=%d waiting_expired=%d events=%+v", cancelledEvents, waitingExpiredEvents, events)
	}
	call, found, err := svc1.store.GetToolCall(ctx, runID, "call-pg-expire-scan")
	if err != nil || !found || call.Status != agentdto.ToolStatusDeferred {
		t.Fatalf("过期后工具调用必须释放为 deferred: %+v found=%v err=%v", call, found, err)
	}
	// 再次扫描幂等：不再新增事件，不重复取消。
	svc1.reconcileWaitingAfterAnswer(ctx)
	svc2.reconcileWaitingAfterAnswer(ctx)
	eventsAfter, err := svc1.store.ListEventsAfter(ctx, runID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != len(events) {
		t.Fatalf("重复过期扫描产生额外事件: before=%d after=%d", len(events), len(eventsAfter))
	}
	if err := svc1.failRun(runID, "stale-owner", 99, "late_terminal", "迟到终态"); !errors.Is(err, ErrStaleLease) && !errors.Is(err, ErrRunClosed) {
		t.Fatalf("旧租约写入必须拒绝: %v", err)
	}
	if len(media.requests) != 0 {
		t.Fatalf("过期清理不得创建付费任务: %d", len(media.requests))
	}
}
