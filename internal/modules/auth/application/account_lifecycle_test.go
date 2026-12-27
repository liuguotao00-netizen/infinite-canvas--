package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/alicebob/miniredis/v2"

	authmodel "mfncanvas/internal/modules/auth/model"
	authrepository "mfncanvas/internal/modules/auth/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

func TestDeleteAccountWrongCodeAndTransactionFailurePreserveData(t *testing.T) {
	env := newAuthEnv(t, "13800000011")
	_, sessionID := env.login(t)
	store := env.svc.store
	ctx := context.Background()

	assertActive := func(label string) {
		t.Helper()
		account, ok, err := userssvc.FindAuthAccountByID(store, env.user.ID)
		if err != nil || !ok || account.Status != userssvc.AuthStatusActive || account.Phone != "13800000011" {
			t.Fatalf("%s: account must remain active and keep phone, account=%+v ok=%v err=%v", label, account, ok, err)
		}
		session, found, err := authrepository.NewStore(store).GetSessionByID(sessionID)
		if err != nil || !found || session.RevokedAt != "" {
			t.Fatalf("%s: session must remain active, session=%+v found=%v err=%v", label, session, found, err)
		}
	}

	var purgeCalls, stopCalls int
	env.svc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			purgeCalls++
			return []string{"run-should-not-stop"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return errors.New("stop failed")
		},
	})
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "000000", ""); err == nil {
		t.Fatal("wrong verification code must fail")
	}
	if purgeCalls != 0 || stopCalls != 0 {
		t.Fatalf("wrong code must not purge or notify stop: purge=%d stop=%d", purgeCalls, stopCalls)
	}
	assertActive("wrong code")

	seedSmsCode(t, env, verifications.SceneDeleteAccount, "13800000011")
	purgeErr := errors.New("agent purge failed")
	env.svc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			return nil, purgeErr
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return nil
		},
	})
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "123456", ""); !errors.Is(err, purgeErr) {
		t.Fatalf("purge failure should be returned, got %v", err)
	}
	if stopCalls != 0 {
		t.Fatalf("transaction failure must not notify stop: %d", stopCalls)
	}
	assertActive("transaction failure")

	seedSmsCode(t, env, verifications.SceneDeleteAccount, "13800000011")
	var stoppedRunIDs []string
	env.svc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			purgeCalls++
			return []string{"run-delete-1"}, nil
		},
		StopUserRuns: func(_ context.Context, userID string, runIDs []string) error {
			stopCalls++
			stoppedRunIDs = append([]string(nil), runIDs...)
			return errors.New("process stop failed")
		},
	})
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "123456", ""); err != nil {
		t.Fatalf("stop notification failure must not fail committed account deletion: %v", err)
	}
	if purgeCalls != 1 || stopCalls != 1 || len(stoppedRunIDs) != 1 || stoppedRunIDs[0] != "run-delete-1" {
		t.Fatalf("expected captured run stop after commit: purge=%d stop=%d runs=%v", purgeCalls, stopCalls, stoppedRunIDs)
	}
	account, ok, err := userssvc.FindAuthAccountByID(store, env.user.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusBan || account.Phone != "" || account.Password != "" {
		t.Fatalf("account should be disabled and phone/password released: account=%+v ok=%v err=%v", account, ok, err)
	}
	session, found, err := authrepository.NewStore(store).GetSessionByID(sessionID)
	if err != nil || !found || session.RevokedAt == "" {
		t.Fatalf("session must be revoked: session=%+v found=%v err=%v", session, found, err)
	}
}

func TestDeleteUserValidationFailureDoesNotPurgeOrStop(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{})
	ctx := context.Background()
	admin, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "guard-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	var purgeCalls, stopCalls int
	svc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			purgeCalls++
			return []string{"run-1"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return nil
		},
	})
	if err := svc.DeleteUser(ctx, nil, admin.ID, admin.ID); err == nil {
		t.Fatal("self delete must fail")
	}
	if err := svc.DeleteUser(ctx, nil, "other-admin", admin.ID); err == nil {
		t.Fatal("deleting last active admin must fail")
	}
	if purgeCalls != 0 || stopCalls != 0 {
		t.Fatalf("rejected delete must not purge or stop: purge=%d stop=%d", purgeCalls, stopCalls)
	}
	if _, ok, err := userssvc.FindAuthAccountByID(store, admin.ID); err != nil || !ok {
		t.Fatalf("rejected delete must keep admin: ok=%v err=%v", ok, err)
	}
}

func TestSaveUserSuspendRevokeSemanticsAndPostCommitStop(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	initial := New(store, Deps{})
	admin, err := initial.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "main-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	admin2, err := initial.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		Username: "second-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	member, err := initial.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		Username: "member-life", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	repo := authrepository.NewStore(store)
	seedSession := func(id, userID string) {
		t.Helper()
		if err := repo.SaveSession(authmodel.UserSession{
			ID: id, UserID: userID, JTI: "jti-" + id, RefreshTokenHash: "hash-" + id,
			CreatedAt: kernel.Now(), LastSeenAt: kernel.Now(), ExpiresAt: "2099-01-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}
	}
	seedSession("sess-member-life", member.ID)
	seedSession("sess-admin2", admin2.ID)

	var suspendUsers []string
	var stopUsers []string
	stopSawBan := false
	svc := New(store, Deps{
		SuspendUserRunsTx: func(_ context.Context, tx *gorm.DB, userID string) ([]string, error) {
			if tx == nil {
				t.Fatal("suspend must run inside the account transaction")
			}
			suspendUsers = append(suspendUsers, userID)
			return []string{"run-" + userID}, nil
		},
		StopUserRuns: func(_ context.Context, userID string, runIDs []string) error {
			stopUsers = append(stopUsers, userID)
			if user, ok, err := userssvc.FindAuthAccountByID(store, userID); err == nil && ok && user.Status == userssvc.AuthStatusBan {
				stopSawBan = true
			}
			return errors.New("stop notification failure")
		},
	})

	// 普通资料编辑保留会话且不触发 Agent 停用。
	if _, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: "member-renamed", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, ""); err != nil {
		t.Fatalf("ordinary edit: %v", err)
	}
	if len(suspendUsers) != 0 || len(stopUsers) != 0 {
		t.Fatalf("ordinary edit must not suspend agent runs: suspend=%v stop=%v", suspendUsers, stopUsers)
	}
	if session, _, _ := repo.GetSessionByID("sess-member-life"); session.RevokedAt != "" {
		t.Fatal("ordinary edit must keep session")
	}

	// 管理员降级：撤销会话，但不触发停用 Agent（账号仍活跃）。
	if _, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: admin2.ID, Username: "second-admin", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, ""); err != nil {
		t.Fatalf("demote admin: %v", err)
	}
	if session, _, _ := repo.GetSessionByID("sess-admin2"); session.RevokedAt == "" {
		t.Fatal("admin demotion must revoke session")
	}
	if len(suspendUsers) != 0 || len(stopUsers) != 0 {
		t.Fatalf("admin demotion must not suspend active account runs: suspend=%v stop=%v", suspendUsers, stopUsers)
	}

	// 改密撤销会话且不触发 Agent 停用。
	if _, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: "member-renamed", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "NewSecret12345!"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if session, _, _ := repo.GetSessionByID("sess-member-life"); session.RevokedAt == "" {
		t.Fatal("password change must revoke session")
	}
	if len(suspendUsers) != 0 || len(stopUsers) != 0 {
		t.Fatalf("password change must not suspend agent runs: suspend=%v stop=%v", suspendUsers, stopUsers)
	}

	// 停用：同事务取消 Agent Run、撤销会话；提交后通知停止，通知失败不回滚停用。
	seedSession("sess-member-ban", member.ID)
	updated, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: "member-renamed", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, "")
	if err != nil {
		t.Fatalf("deactivate member must commit even when stop notification fails: %v", err)
	}
	if updated.Status != userssvc.AuthStatusBan {
		t.Fatalf("updated status=%s", updated.Status)
	}
	if len(suspendUsers) != 1 || suspendUsers[0] != member.ID || len(stopUsers) != 1 || stopUsers[0] != member.ID || !stopSawBan {
		t.Fatalf("deactivation order wrong: suspend=%v stop=%v stopSawBan=%v", suspendUsers, stopUsers, stopSawBan)
	}
	if session, _, _ := repo.GetSessionByID("sess-member-ban"); session.RevokedAt == "" {
		t.Fatal("deactivation must revoke session")
	}
}

func TestConcurrentDemoteLastActiveAdminsKeepsOne(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	svc := New(store, Deps{})
	adminA, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "concurrent-admin-a", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	adminB, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "concurrent-admin-b", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-gate
		_, errs[0] = svc.SaveUser(ctx, nil, adminB.ID, userssvc.AuthAccount{
			ID: adminA.ID, Username: adminA.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
		}, "")
	}()
	go func() {
		defer wg.Done()
		<-gate
		_, errs[1] = svc.SaveUser(ctx, nil, adminA.ID, userssvc.AuthAccount{
			ID: adminB.ID, Username: adminB.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
		}, "")
	}()
	close(gate)
	wg.Wait()
	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		}
	}
	var activeAdmins int64
	if err := store.Model(&usersdto.User{}).Where("role = ? AND status = ?", usersdto.UserRoleAdmin, usersdto.UserStatusActive).Count(&activeAdmins).Error; err != nil {
		t.Fatal(err)
	}
	if success != 1 || activeAdmins != 1 {
		t.Fatalf("concurrent demotion must keep exactly one active admin: success=%d active=%d errs=%v", success, activeAdmins, errs)
	}
}

func TestSaveUserAuditFailureRollsBackDisableAndAgentCancel(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	svc := New(store, Deps{})
	admin, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "audit-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	member, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		Username: "audit-member", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	repo := authrepository.NewStore(store)
	if err := repo.SaveSession(authmodel.UserSession{
		ID: "sess-audit-rollback", UserID: member.ID, JTI: "jti-audit", RefreshTokenHash: "hash-audit",
		CreatedAt: kernel.Now(), LastSeenAt: kernel.Now(), ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Callback().Create().Before("gorm:create").Register("test_fail_auth_audit", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "admin_audit_events" {
			tx.AddError(errors.New("audit storage unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Callback().Create().Remove("test_fail_auth_audit") })
	suspendCalls, stopCalls := 0, 0
	svc = New(store, Deps{
		SuspendUserRunsTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			suspendCalls++
			return []string{"run-audit"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return nil
		},
	})
	if _, err := svc.SaveUser(ctx, nil, admin.ID, userssvc.AuthAccount{
		ID: member.ID, Username: member.Username, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, ""); err == nil {
		t.Fatal("audit failure must fail SaveUser")
	}
	if stopCalls != 0 {
		t.Fatalf("rolled back transaction must not notify stop: %d", stopCalls)
	}
	account, ok, err := userssvc.FindAuthAccountByID(store, member.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusActive {
		t.Fatalf("disable must roll back with audit failure: account=%+v ok=%v err=%v", account, ok, err)
	}
	if session, _, _ := repo.GetSessionByID("sess-audit-rollback"); session.RevokedAt != "" {
		t.Fatal("session revoke must roll back with audit failure")
	}
	// 事务回滚后无可观察的 suspend 副作用；回调在审计失败前已执行一次。
	if suspendCalls != 1 {
		t.Fatalf("suspend callback should run once inside rolled back transaction: %d", suspendCalls)
	}
}

func TestDeleteAccountAuditFailureRollsBackAccountSessionAndAgentData(t *testing.T) {
	env := newAuthEnv(t, "13800000031")
	_, sessionID := env.login(t)
	store := env.svc.store
	ctx := context.Background()
	seedSmsCode(t, env, verifications.SceneDeleteAccount, "13800000031")
	stopCalls := 0
	env.svc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			return []string{"run-delete-account-audit"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return nil
		},
	})
	if err := store.Callback().Update().Before("gorm:update").Register("test_fail_delete_account_session_revoke", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "user_sessions" {
			tx.AddError(errors.New("session store unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "123456", ""); err == nil {
		t.Fatal("session revoke failure must fail and roll back DeleteAccount")
	}
	if stopCalls != 0 {
		t.Fatalf("rolled back DeleteAccount must not notify stop: %d", stopCalls)
	}
	account, ok, err := userssvc.FindAuthAccountByID(store, env.user.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusActive || account.Phone != "13800000031" || account.Password == "" {
		t.Fatalf("account must stay active with credentials/phone after audit rollback: account=%+v ok=%v err=%v", account, ok, err)
	}
	if session, found, err := authrepository.NewStore(store).GetSessionByID(sessionID); err != nil || !found || session.RevokedAt != "" {
		t.Fatalf("session must stay active after audit rollback: session=%+v found=%v err=%v", session, found, err)
	}
	var auditCount int64
	if err := store.Table("admin_audit_events").Where("action = ? AND target_id = ?", "user.delete", env.user.ID).Count(&auditCount).Error; err != nil || auditCount != 0 {
		t.Fatalf("failed audit must roll back without row: count=%d err=%v", auditCount, err)
	}
	// 一次性验证码已在事务前消费，重放同一验证码不得产生副作用。
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "123456", ""); err == nil {
		t.Fatal("consumed verification code replay must fail")
	}
	if stopCalls != 0 {
		t.Fatalf("code replay must not notify stop: %d", stopCalls)
	}
	if err := store.Callback().Update().Remove("test_fail_delete_account_session_revoke"); err != nil {
		t.Fatal(err)
	}
	seedSmsCode(t, env, verifications.SceneDeleteAccount, "13800000031")
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "123456", ""); err != nil {
		t.Fatalf("DeleteAccount should commit after session store recovery: %v", err)
	}
	if stopCalls != 1 {
		t.Fatalf("committed DeleteAccount must notify stop once: %d", stopCalls)
	}
	if err := store.Table("admin_audit_events").Where("action = ? AND target_id = ?", "user.delete", env.user.ID).Count(&auditCount).Error; err != nil || auditCount != 0 {
		t.Fatalf("committed self-service DeleteAccount must not write admin_audit_events: count=%d err=%v", auditCount, err)
	}
}

func TestDeleteAccountAndDeleteUserCacheFailureDoesNotReportCommittedAsFailed(t *testing.T) {
	env := newAuthEnv(t, "13800000032")
	_, sessionID := env.login(t)
	seedSmsCode(t, env, verifications.SceneDeleteAccount, "13800000032")
	stopCalls := 0
	env.svc = New(env.svc.store, Deps{
		// 事务内关闭 Redis 管理器，模拟提交后清理会话缓存的基础设施失败。
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			_ = env.manager.Close()
			return []string{"run-cache-fail"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return errors.New("stop notification failed")
		},
	})
	if err := env.svc.DeleteAccount(context.Background(), env.manager, env.user.ID, "123456", ""); err != nil {
		t.Fatalf("committed DeleteAccount must not report cache/stop failure as uncommitted: %v", err)
	}
	if stopCalls != 1 {
		t.Fatalf("DeleteAccount must still notify stop once: %d", stopCalls)
	}
	account, ok, err := userssvc.FindAuthAccountByID(env.svc.store, env.user.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusBan {
		t.Fatalf("account deletion must stay committed: account=%+v ok=%v err=%v", account, ok, err)
	}
	if session, found, err := authrepository.NewStore(env.svc.store).GetSessionByID(sessionID); err != nil || !found || session.RevokedAt == "" {
		t.Fatalf("session must stay revoked: session=%+v found=%v err=%v", session, found, err)
	}

	store := testdb.OpenTestDB(t)
	userSvc := New(store, Deps{})
	admin, err := userSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
		Username: "cache-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	target, err := userSvc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
		Username: "cache-target", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	userStopCalls := 0
	userSvc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			return []string{"run-user-cache-fail"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			userStopCalls++
			return errors.New("stop notification failed")
		},
	})
	closedManager := platformredis.NewManager()
	if err := closedManager.Close(); err != nil {
		_ = err
	}
	if err := userSvc.DeleteUser(context.Background(), closedManager, admin.ID, target.ID); err != nil {
		t.Fatalf("committed DeleteUser must not report cache/stop failure as uncommitted: %v", err)
	}
	if userStopCalls != 1 {
		t.Fatalf("DeleteUser must still notify stop once: %d", userStopCalls)
	}
	if _, ok, err := userssvc.FindAuthAccountByID(store, target.ID); err != nil || ok {
		t.Fatalf("target deletion must stay committed: ok=%v err=%v", ok, err)
	}
}

func TestDeleteAccountLastActiveAdminConcurrentProtection(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	svc := New(store, Deps{})
	adminA, err := svc.SaveUser(ctx, nil, "", userssvc.AuthAccount{
		Username: "self-delete-admin-a", Phone: "13800000041", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	adminB, err := svc.SaveUser(ctx, nil, adminA.ID, userssvc.AuthAccount{
		Username: "self-delete-admin-b", Phone: "13800000042", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	prevAddr, prevPrefix, prevSecret := config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret
	server := miniredis.RunT(t)
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret = server.Addr(), "test-delete-account-concurrent", "test-secret-test-secret-test-secret"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret = prevAddr, prevPrefix, prevSecret
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })
	for _, phone := range []string{"13800000041", "13800000042"} {
		if err := storeSmsCode(ctx, manager, verifications.SceneDeleteAccount, phone, "123456", time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	gate := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	targets := []string{adminA.ID, adminB.ID}
	for index := range targets {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-gate
			errs[idx] = svc.DeleteAccount(ctx, manager, targets[idx], "123456", "")
		}(index)
	}
	close(gate)
	wg.Wait()
	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		}
	}
	var activeAdmins int64
	if err := store.Model(&usersdto.User{}).Where("role = ? AND status = ?", usersdto.UserRoleAdmin, usersdto.UserStatusActive).Count(&activeAdmins).Error; err != nil {
		t.Fatal(err)
	}
	if success != 1 || activeAdmins != 1 {
		t.Fatalf("concurrent self-delete of last two admins must keep exactly one: success=%d active=%d errs=%v", success, activeAdmins, errs)
	}
}

// TestDeleteAccountWithoutPhoneUsesCurrentPassword 验证无手机账号支持使用当前密码直接注销，
// 不强制先绑定手机；同时校验密码错误/空密码拦截、最后管理员保护以及有手机账号不能降级用密码绕过短信校验。
func TestDeleteAccountWithoutPhoneUsesCurrentPassword(t *testing.T) {
	env := newAuthEnv(t, "")
	_, sessionID := env.login(t)
	store := env.svc.store
	ctx := context.Background()

	var purgeCalls, stopCalls int
	env.svc = New(store, Deps{
		PurgeUserDataTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			purgeCalls++
			return []string{"run-no-phone-delete"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return nil
		},
	})

	// 1. 空密码或错误密码必须拒绝，且不触碰会话和 Agent 数据。
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "", ""); err == nil {
		t.Fatal("empty password must fail for phone-less account")
	}
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "", "WrongPass123!"); err == nil {
		t.Fatal("wrong password must fail for phone-less account")
	}
	if purgeCalls != 0 || stopCalls != 0 {
		t.Fatalf("rejected delete must not purge or stop: purge=%d stop=%d", purgeCalls, stopCalls)
	}

	// 2. 正确密码注销成功：禁用账号、清密码、吊销会话、清 Agent 数据、写审计。
	if err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "", "Secret12345!"); err != nil {
		t.Fatalf("DeleteAccount by password failed: %v", err)
	}
	if purgeCalls != 1 || stopCalls != 1 {
		t.Fatalf("expected purge=1 stop=1, got %d/%d", purgeCalls, stopCalls)
	}
	account, ok, err := userssvc.FindAuthAccountByID(store, env.user.ID)
	if err != nil || !ok || account.Status != userssvc.AuthStatusBan || account.Password != "" {
		t.Fatalf("account should be banned with password cleared: account=%+v ok=%v err=%v", account, ok, err)
	}
	session, found, err := authrepository.NewStore(store).GetSessionByID(sessionID)
	if err != nil || !found || session.RevokedAt == "" {
		t.Fatalf("session must be revoked: session=%+v found=%v err=%v", session, found, err)
	}
	// C 端自助注销走脱敏结构化应用日志，不得污染管理员审计表 admin_audit_events。
	var auditCount int64
	if err := store.Table("admin_audit_events").Where("action = ? AND target_id = ?", "user.delete", env.user.ID).Count(&auditCount).Error; err != nil || auditCount != 0 {
		t.Fatalf("self-service DeleteAccount must not write admin_audit_events, got %d err=%v", auditCount, err)
	}

	// 3. 无手机的最后一个活跃管理员也不能用密码注销。
	soleAdmin, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "sole-no-phone-admin", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.svc.DeleteAccount(ctx, env.manager, soleAdmin.ID, "", "Secret12345!"); err == nil {
		t.Fatal("last active phone-less admin must not be able to self-delete")
	}

	// 4. 已绑定手机号的账号即使传入正确密码但未提供短信验证码，也必须走短信校验路径拒绝。
	boundUser, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "bound-phone-delete", Phone: "13800000099", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.svc.DeleteAccount(ctx, env.manager, boundUser.ID, "", "Secret12345!"); err == nil {
		t.Fatal("bound-phone account must still require sms verification code")
	}
}
