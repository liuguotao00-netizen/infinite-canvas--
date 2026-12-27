package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	agentapp "mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	authmodel "mfncanvas/internal/modules/auth/model"
	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

func seedAgentLifecycleFixture(t *testing.T, store *gorm.DB, userID, runID, status string) {
	t.Helper()
	now := time.Now().UTC()
	run := &agentmodel.AgentRun{
		ID: runID, UserID: userID, ProjectID: "p1", ConversationID: "c1", Status: status,
		IdempotencyKey: "idem-" + runID, RequestHash: "hash", Revision: 1, StateJSON: "{}",
		ActiveTaskID: "task-inflight", CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(run).Error; err != nil {
		t.Fatalf("seed agent run: %v", err)
	}
	if err := store.Create(&agentmodel.AgentRunEvent{
		RunID: runID, Sequence: 1, Kind: agentdto.EventRunStatus, PayloadJSON: "{}", CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed agent event: %v", err)
	}
	if err := store.Create(&agentmodel.ConversationWork{
		UserID: userID, ProjectID: "p1", ConversationID: "c1", Version: 1, Payload: "{}",
	}).Error; err != nil {
		t.Fatalf("seed agent work: %v", err)
	}
}

func agentLifecycleRunExists(t *testing.T, store *gorm.DB, runID string) bool {
	t.Helper()
	var count int64
	if err := store.Model(&agentmodel.AgentRun{}).Where("id = ?", runID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count > 0
}

func agentLifecycleWorkExists(t *testing.T, store *gorm.DB, userID string) bool {
	t.Helper()
	var count int64
	if err := store.Model(&agentmodel.ConversationWork{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count > 0
}

func seedUserSession(t *testing.T, store *gorm.DB, sessionID, userID string) {
	t.Helper()
	if err := authrepository.NewStore(store).SaveSession(authmodel.UserSession{
		ID: sessionID, UserID: userID, JTI: "jti-" + sessionID, RefreshTokenHash: "hash-" + sessionID,
		CreatedAt: time.Now().UTC().Format(time.RFC3339), LastSeenAt: time.Now().UTC().Format(time.RFC3339),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
}

func registerAuditFailureCallback(t *testing.T, store *gorm.DB, name string) {
	t.Helper()
	if err := store.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "admin_audit_events" {
			tx.AddError(errors.New("audit storage unavailable"))
		}
	}); err != nil {
		t.Fatalf("register audit failure: %v", err)
	}
	t.Cleanup(func() { _ = store.Callback().Create().Remove(name) })
}

func TestSaveUserDeactivationCancelsRunsInTxAndRollsBackOnAuditFailure(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	stopCalls := 0
	var stoppedRunIDs []string
	stopErr := errors.New("process stop notification failed")
	svc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), agentAccountHooks{
		SuspendUserRunsTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.SuspendUserRunsInTx(ctx, tx, userID)
		},
		PurgeUserDataTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.PurgeUserInTx(ctx, tx, userID)
		},
		StopUserRuns: func(_ context.Context, _ string, runIDs []string) error {
			stopCalls++
			stoppedRunIDs = append([]string(nil), runIDs...)
			return stopErr
		},
	})
	admin, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "lifecycle-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	member, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		Username: "lifecycle-member", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	seedUserSession(t, store, "sess-lifecycle", member.ID)
	seedAgentLifecycleFixture(t, store, member.ID, "run-deactivate-1", agentdto.RunStatusRunning)

	registerAuditFailureCallback(t, store, "test_fail_deactivate_audit")
	if _, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: member.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, ""); err == nil {
		t.Fatal("audit failure must fail deactivation")
	}
	if stopCalls != 0 {
		t.Fatalf("rolled back deactivation must not notify stop: %d", stopCalls)
	}
	account, ok, err := userssvc.FindAuthAccountByID(store, member.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusActive {
		t.Fatalf("account must stay active after rollback: account=%+v ok=%v err=%v", account, ok, err)
	}
	session, found, err := authrepository.NewStore(store).GetSessionByID("sess-lifecycle")
	if err != nil || !found || session.RevokedAt != "" {
		t.Fatalf("session must stay active after rollback: session=%+v found=%v err=%v", session, found, err)
	}
	run, found, err := agentappRunByID(store, "run-deactivate-1")
	if err != nil || !found || run.Status != agentdto.RunStatusRunning || run.ActiveTaskID != "task-inflight" {
		t.Fatalf("agent run must roll back with account transaction: run=%+v found=%v err=%v", run, found, err)
	}
	if !agentLifecycleWorkExists(t, store, member.ID) {
		t.Fatal("agent work record must be preserved after rolled back deactivation")
	}

	// 提交后即使进程停止通知失败，停用与 Agent 取消也不回滚；在途任务只保留事实、不重新提交或取消。
	if err := store.Callback().Create().Remove("test_fail_deactivate_audit"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: member.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, ""); err != nil {
		t.Fatalf("deactivation must commit despite stop notification failure: %v", err)
	}
	if stopCalls != 1 || len(stoppedRunIDs) != 1 || stoppedRunIDs[0] != "run-deactivate-1" {
		t.Fatalf("stop notification must receive captured run identity: calls=%d runs=%v", stopCalls, stoppedRunIDs)
	}
	account, ok, err = userssvc.FindAuthAccountByID(store, member.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusBan {
		t.Fatalf("account should be disabled after commit: account=%+v ok=%v err=%v", account, ok, err)
	}
	session, found, err = authrepository.NewStore(store).GetSessionByID("sess-lifecycle")
	if err != nil || !found || session.RevokedAt == "" {
		t.Fatalf("session should be revoked after commit: session=%+v found=%v err=%v", session, found, err)
	}
	run, found, err = agentappRunByID(store, "run-deactivate-1")
	if err != nil || !found || run.Status != agentdto.RunStatusCancelled || run.ErrorCode != "account_disabled" || run.ActiveTaskID != "" {
		t.Fatalf("agent run should be cancelled in account transaction: run=%+v found=%v err=%v", run, found, err)
	}
	var events []agentmodel.AgentRunEvent
	if err := store.Where("run_id = ?", "run-deactivate-1").Order("sequence asc").Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	cancelledEvent := false
	for _, event := range events {
		if event.Kind == agentdto.EventRunCancelled {
			cancelledEvent = true
		}
	}
	if !cancelledEvent || !agentLifecycleWorkExists(t, store, member.ID) {
		t.Fatalf("deactivation should keep work history and append cancel event: events=%+v", events)
	}
}

func agentappRunByID(store *gorm.DB, runID string) (*agentmodel.AgentRun, bool, error) {
	var run agentmodel.AgentRun
	err := store.Where("id = ?", runID).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &run, true, nil
}

func TestDeleteUserAuditFailureRollsBackAgentDataAndSuccessPurgeSurvivesStopFailure(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	stopCalls := 0
	var stoppedRunIDs []string
	svc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), agentAccountHooks{
		PurgeUserDataTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.PurgeUserInTx(ctx, tx, userID)
		},
		StopUserRuns: func(_ context.Context, _ string, runIDs []string) error {
			stopCalls++
			stoppedRunIDs = append([]string(nil), runIDs...)
			return errors.New("process stop failed")
		},
	})
	admin, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "delete-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	target, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		Username: "delete-target", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	seedUserSession(t, store, "sess-delete-target", target.ID)
	seedAgentLifecycleFixture(t, store, target.ID, "run-delete-1", agentdto.RunStatusRunning)

	registerAuditFailureCallback(t, store, "test_fail_delete_audit")
	if err := svc.DeleteUser(ctx, nil, admin.ID, target.ID); err == nil {
		t.Fatal("audit failure must fail DeleteUser")
	}
	if stopCalls != 0 {
		t.Fatalf("rolled back delete must not notify stop: %d", stopCalls)
	}
	if _, ok, err := userssvc.FindAuthAccountByID(store, target.ID); err != nil || !ok {
		t.Fatalf("user must remain after audit rollback: ok=%v err=%v", ok, err)
	}
	if session, _, _ := authrepository.NewStore(store).GetSessionByID("sess-delete-target"); session.RevokedAt != "" {
		t.Fatal("session must remain active after audit rollback")
	}
	if !agentLifecycleRunExists(t, store, "run-delete-1") || !agentLifecycleWorkExists(t, store, target.ID) {
		t.Fatal("agent history and work must remain after audit rollback")
	}

	if err := store.Callback().Create().Remove("test_fail_delete_audit"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(ctx, nil, admin.ID, target.ID); err != nil {
		t.Fatalf("DeleteUser should commit even when stop notification fails: %v", err)
	}
	if stopCalls != 1 || len(stoppedRunIDs) != 1 || stoppedRunIDs[0] != "run-delete-1" {
		t.Fatalf("stop notification must receive captured active run: calls=%d runs=%v", stopCalls, stoppedRunIDs)
	}
	if _, ok, err := userssvc.FindAuthAccountByID(store, target.ID); err != nil || ok {
		t.Fatalf("user should be deleted: ok=%v err=%v", ok, err)
	}
	if session, _, _ := authrepository.NewStore(store).GetSessionByID("sess-delete-target"); session.RevokedAt == "" {
		t.Fatal("session must be revoked on committed delete")
	}
	if agentLifecycleRunExists(t, store, "run-delete-1") || agentLifecycleWorkExists(t, store, target.ID) {
		t.Fatal("agent history and work must be purged on committed delete")
	}
	var eventCount int64
	if err := store.Model(&agentmodel.AgentRunEvent{}).Where("run_id = ?", "run-delete-1").Count(&eventCount).Error; err != nil || eventCount != 0 {
		t.Fatalf("agent events must be purged: count=%d err=%v", eventCount, err)
	}
}

func TestDeleteAccountWrongCodePreservesAgentDataAndValidDeleteStopsCapturedRun(t *testing.T) {
	prevAddr, prevPrefix, prevSecret := config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret
	server := miniredis.RunT(t)
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret = server.Addr(), "test-bootstrap-lifecycle", "test-secret-test-secret-test-secret"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret = prevAddr, prevPrefix, prevSecret
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })
	store := openTestStore(t)
	ctx := context.Background()
	stopCalls := 0
	var stoppedRunIDs []string
	svc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), agentAccountHooks{
		PurgeUserDataTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.PurgeUserInTx(ctx, tx, userID)
		},
		StopUserRuns: func(_ context.Context, _ string, runIDs []string) error {
			stopCalls++
			stoppedRunIDs = append([]string(nil), runIDs...)
			return errors.New("process stop failed")
		},
	})
	user, err := svc.SaveUser(ctx, manager, "", userssvc.AuthAccount{
		Username: "account-delete-user", Phone: "13800000021", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	seedUserSession(t, store, "sess-account-delete", user.ID)
	seedAgentLifecycleFixture(t, store, user.ID, "run-account-delete", agentdto.RunStatusRunning)

	if err := svc.DeleteAccount(ctx, manager, user.ID, "000000", ""); err == nil {
		t.Fatal("wrong verification code must fail")
	}
	if stopCalls != 0 {
		t.Fatalf("wrong code must not notify stop: %d", stopCalls)
	}
	account, ok, err := userssvc.FindAuthAccountByID(store, user.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusActive || account.Phone != "13800000021" {
		t.Fatalf("wrong code must preserve account: account=%+v ok=%v err=%v", account, ok, err)
	}
	if session, _, _ := authrepository.NewStore(store).GetSessionByID("sess-account-delete"); session.RevokedAt != "" {
		t.Fatal("wrong code must preserve session")
	}
	if !agentLifecycleRunExists(t, store, "run-account-delete") || !agentLifecycleWorkExists(t, store, user.ID) {
		t.Fatal("wrong code must preserve agent history and work")
	}

	client, err := manager.Client()
	if err != nil {
		t.Fatal(err)
	}
	key := authsvc.SmsCodeRedisKey(verifications.SceneDeleteAccount, "13800000021")
	if err := client.HSet(ctx, key, map[string]any{
		authsvc.SmsFieldHash:     authsvc.SmsCodeHash(verifications.SceneDeleteAccount, "13800000021", "123456"),
		authsvc.SmsFieldAttempts: 0,
	}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.Expire(ctx, key, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAccount(ctx, manager, user.ID, "123456", ""); err != nil {
		t.Fatalf("DeleteAccount should commit despite stop notification failure: %v", err)
	}
	if stopCalls != 1 || len(stoppedRunIDs) != 1 || stoppedRunIDs[0] != "run-account-delete" {
		t.Fatalf("stored active run id should be notified after commit: calls=%d runs=%v", stopCalls, stoppedRunIDs)
	}
	account, ok, err = userssvc.FindAuthAccountByID(store, user.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusBan || account.Phone != "" || account.Password != "" {
		t.Fatalf("account should be disabled and phone released: account=%+v ok=%v err=%v", account, ok, err)
	}
	if session, _, _ := authrepository.NewStore(store).GetSessionByID("sess-account-delete"); session.RevokedAt == "" {
		t.Fatal("session must be revoked on committed account deletion")
	}
	if agentLifecycleRunExists(t, store, "run-account-delete") || agentLifecycleWorkExists(t, store, user.ID) {
		t.Fatal("agent history and work must be purged on committed account deletion")
	}
}
