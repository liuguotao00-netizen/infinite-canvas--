package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/kernel"
)

func TestAdminListUsersAndBulkDisable(t *testing.T) {
	store := testdb.OpenTestDB(t)
	revoked := []string{}
	cleared := []string{}
	svc := New(store, Deps{
		AdminCreditAccount: func(_ *gorm.DB, userID string) (dto.AdminCreditAccount, error) {
			return dto.AdminCreditAccount{AvailableMicrocredits: 10}, nil
		},
		RevokeUserSessions: func(_ context.Context, _ *gorm.DB, userID string) error {
			revoked = append(revoked, userID)
			return nil
		},
		ClearSessionCache: func(_ context.Context, userID string) error {
			cleared = append(cleared, userID)
			return nil
		},
	})
	admin := dto.User{ID: "admin-1", Username: "admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, Password: "secret"}
	target := dto.User{ID: "user-1", Username: "target", Role: dto.UserRoleUser, Status: dto.UserStatusActive}
	if _, err := repository.NewStore(store).SaveUser(admin); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.NewStore(store).SaveUser(target); err != nil {
		t.Fatal(err)
	}
	list, err := svc.AdminListUsers(dto.Actor{ID: "admin-1", Role: "admin"}, kernel.Query{Page: 1, PageSize: 10}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 2 {
		t.Fatalf("total=%d", list.Total)
	}
	for _, item := range list.Items {
		if item.CreditAccount.AvailableMicrocredits != 10 {
			t.Fatalf("typed credits projection=%+v", item.CreditAccount)
		}
	}
	// credits 投影失败必须显式返回错误而不是伪装 0。
	failing := New(store, Deps{
		AdminCreditAccount: func(_ *gorm.DB, userID string) (dto.AdminCreditAccount, error) {
			return dto.AdminCreditAccount{}, errors.New("credit account unavailable")
		},
	})
	if _, err := failing.AdminListUsers(dto.Actor{ID: "admin-1", Role: "admin"}, kernel.Query{Page: 1, PageSize: 10}, "", ""); err == nil {
		t.Fatal("expected credit account projection error")
	}
	if _, err := svc.AdminListUsers(dto.Actor{ID: "user-1", Role: "user"}, kernel.Query{}, "", ""); err == nil {
		t.Fatal("expected admin permission error")
	}
	result, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "admin-1", Role: "admin"}, []string{"user-1", "admin-1", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Disabled != 1 || len(revoked) != 1 || revoked[0] != "user-1" || len(cleared) != 1 || cleared[0] != "user-1" {
		t.Fatalf("result=%+v revoked=%v cleared=%v", result, revoked, cleared)
	}
	users, _, _ := repository.NewStore(store).ListUsersFiltered(kernel.Query{Page: 1, PageSize: 10}, "", "")
	for _, u := range users {
		if u.ID == "user-1" && u.Status != dto.UserStatusBan {
			t.Fatalf("user status=%s", u.Status)
		}
	}
	if _, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "admin-1", Role: "admin"}, nil); err == nil {
		t.Fatal("expected empty ids error")
	}
}

func TestAdminListUsersUsesBatchAdminCreditAccounts(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := repository.NewStore(store)
	for _, u := range []dto.User{
		{ID: "batch-admin", Username: "batch-admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, Password: "secret"},
		{ID: "batch-u1", Username: "batch-u1", Role: dto.UserRoleUser, Status: dto.UserStatusActive},
		{ID: "batch-u2", Username: "batch-u2", Role: dto.UserRoleUser, Status: dto.UserStatusActive},
	} {
		if _, err := repo.SaveUser(u); err != nil {
			t.Fatal(err)
		}
	}

	batchCalls := 0
	singleCalls := 0
	svc := New(store, Deps{
		AdminCreditAccount: func(_ *gorm.DB, _ string) (dto.AdminCreditAccount, error) {
			singleCalls++
			return dto.AdminCreditAccount{}, nil
		},
		BatchAdminCreditAccounts: func(_ *gorm.DB, userIDs []string) (map[string]dto.AdminCreditAccount, error) {
			batchCalls++
			out := make(map[string]dto.AdminCreditAccount, len(userIDs))
			for _, id := range userIDs {
				out[id] = dto.AdminCreditAccount{AvailableMicrocredits: int64(len(id) * 100)}
			}
			return out, nil
		},
	})
	list, err := svc.AdminListUsers(dto.Actor{ID: "batch-admin", Role: "admin"}, kernel.Query{Page: 1, PageSize: 10}, "", "")
	if err != nil {
		t.Fatalf("AdminListUsers: %v", err)
	}
	if list.Total != 3 || len(list.Items) != 3 {
		t.Fatalf("total=%d items=%d", list.Total, len(list.Items))
	}
	if batchCalls != 1 || singleCalls != 0 {
		t.Fatalf("expected 1 batch call and 0 single calls, got batch=%d single=%d", batchCalls, singleCalls)
	}
	for _, item := range list.Items {
		if item.User.Password != "" {
			t.Fatalf("password must be scrubbed: %+v", item.User)
		}
		if want := int64(len(item.User.ID) * 100); item.CreditAccount.AvailableMicrocredits != want {
			t.Fatalf("user %s credits=%d want=%d", item.User.ID, item.CreditAccount.AvailableMicrocredits, want)
		}
	}

	// 批量查询失败必须显式向上返回。
	failing := New(store, Deps{
		BatchAdminCreditAccounts: func(_ *gorm.DB, _ []string) (map[string]dto.AdminCreditAccount, error) {
			return nil, errors.New("batch credit query failed")
		},
	})
	if _, err := failing.AdminListUsers(dto.Actor{ID: "batch-admin", Role: "admin"}, kernel.Query{Page: 1, PageSize: 10}, "", ""); err == nil {
		t.Fatal("expected batch credit error propagated")
	}
}

func TestAdminBulkDisableUsersCacheFailureKeepsCommittedAndContinues(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := repository.NewStore(store)
	var revoked, cleared, stopped []string
	var mu sync.Mutex
	cacheFailures := map[string]bool{"user-2": true, "user-3": true}
	svc := New(store, Deps{
		RevokeUserSessions: func(_ context.Context, _ *gorm.DB, userID string) error {
			mu.Lock()
			revoked = append(revoked, userID)
			mu.Unlock()
			return nil
		},
		SuspendUserRunsTx: func(_ context.Context, _ *gorm.DB, userID string) ([]string, error) {
			return []string{"run-" + userID}, nil
		},
		StopUserRuns: func(_ context.Context, userID string, runIDs []string) error {
			mu.Lock()
			stopped = append(stopped, userID)
			mu.Unlock()
			return errors.New("stop notification failed")
		},
		ClearSessionCache: func(_ context.Context, userID string) error {
			mu.Lock()
			cleared = append(cleared, userID)
			fail := cacheFailures[userID]
			mu.Unlock()
			if fail {
				return errors.New("redis unavailable")
			}
			return nil
		},
	})
	admin := dto.User{ID: "admin-1", Username: "admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive}
	if _, err := repo.SaveUser(admin); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"user-2", "user-3"} {
		if _, err := repo.SaveUser(dto.User{ID: id, Username: "target-" + id, Role: dto.UserRoleUser, Status: dto.UserStatusActive}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "admin-1", Role: "admin"}, []string{"user-2", "user-3"})
	if err != nil {
		t.Fatalf("post-commit cache/stop failure must not fail committed bulk disable: %v", err)
	}
	if result.Disabled != 2 {
		t.Fatalf("committed users must be counted even when cache/stop fails, result=%+v", result)
	}
	for _, id := range []string{"user-2", "user-3"} {
		user, ok, getErr := repo.GetUserByID(id)
		if getErr != nil || !ok || user.Status != dto.UserStatusBan {
			t.Fatalf("ban must already be committed for %s: user=%+v ok=%v err=%v", id, user, ok, getErr)
		}
	}
	if len(revoked) != 2 || len(stopped) != 2 || len(cleared) != 2 {
		t.Fatalf("cache failure must continue processing subsequent users: revoked=%v stopped=%v cleared=%v", revoked, stopped, cleared)
	}
	// 缓存恢复后调用方可重试同一批禁用以清掉缓存并收敛，不再因已提交业务得到失败。
	mu.Lock()
	cacheFailures = map[string]bool{}
	cleared = nil
	mu.Unlock()
	retry, retryErr := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "admin-1", Role: "admin"}, []string{"user-2", "user-3"})
	if retryErr != nil || retry.Disabled != 2 {
		t.Fatalf("retry after cache recovery should converge: result=%+v err=%v", retry, retryErr)
	}
	if len(cleared) != 2 {
		t.Fatalf("retry should clear session cache for both users: %v", cleared)
	}
}

func TestAdminBulkDisableUsersSuspendsRunsInTxAndStopsAfterCommit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := repository.NewStore(store)
	now := kernel.Now()
	for _, user := range []dto.User{
		{ID: "actor-admin", Username: "actor-admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
		{ID: "target-user", Username: "target-user", Role: dto.UserRoleUser, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
	} {
		if _, err := repo.SaveUser(user); err != nil {
			t.Fatal(err)
		}
	}
	var order []string
	var capturedRunIDs []string
	svc := New(store, Deps{
		RevokeUserSessions: func(_ context.Context, tx *gorm.DB, userID string) error {
			order = append(order, "revoke:"+userID)
			if tx == nil {
				t.Fatal("revoke must run inside transaction")
			}
			return nil
		},
		ClearSessionCache: func(_ context.Context, userID string) error {
			order = append(order, "cache:"+userID)
			return nil
		},
		SuspendUserRunsTx: func(_ context.Context, tx *gorm.DB, userID string) ([]string, error) {
			order = append(order, "suspend:"+userID)
			if tx == nil {
				t.Fatal("suspend must run inside transaction")
			}
			// 同一事务内应可见用户状态已更新为 ban。
			user, ok, err := repository.NewStore(tx).GetUserByID(userID)
			if err != nil || !ok || user.Status != dto.UserStatusBan {
				t.Fatalf("suspend must see disabled user in tx: user=%+v ok=%v err=%v", user, ok, err)
			}
			return []string{"run-target-1"}, nil
		},
		StopUserRuns: func(ctx context.Context, userID string, runIDs []string) error {
			order = append(order, "stop:"+userID)
			capturedRunIDs = append([]string(nil), runIDs...)
			// 提交后回调必须看到已提交的 ban 状态。
			user, ok, err := repo.GetUserByID(userID)
			if err != nil || !ok || user.Status != dto.UserStatusBan {
				t.Fatalf("stop must observe committed ban: user=%+v ok=%v err=%v", user, ok, err)
			}
			return errors.New("stop notification failed")
		},
	})
	result, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "actor-admin", Role: string(dto.UserRoleAdmin)}, []string{"target-user"})
	if err != nil || result.Disabled != 1 {
		t.Fatalf("bulk disable result=%+v err=%v", result, err)
	}
	if len(order) != 4 || order[0] != "suspend:target-user" || order[1] != "revoke:target-user" || order[2] != "stop:target-user" || order[3] != "cache:target-user" {
		t.Fatalf("unexpected lifecycle order: %v", order)
	}
	if len(capturedRunIDs) != 1 || capturedRunIDs[0] != "run-target-1" {
		t.Fatalf("captured run ids=%v", capturedRunIDs)
	}
}

func TestAdminBulkDisableUsersConcurrentLastAdminsKeepsOne(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := repository.NewStore(store)
	now := kernel.Now()
	for _, user := range []dto.User{
		{ID: "bulk-admin-a", Username: "bulk-admin-a", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
		{ID: "bulk-admin-b", Username: "bulk-admin-b", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
	} {
		if _, err := repo.SaveUser(user); err != nil {
			t.Fatal(err)
		}
	}
	suspended := 0
	var mu sync.Mutex
	svc := New(store, Deps{
		SuspendUserRunsTx: func(_ context.Context, _ *gorm.DB, _ string) ([]string, error) {
			mu.Lock()
			suspended++
			mu.Unlock()
			return nil, nil
		},
	})
	actor := dto.Actor{ID: "ghost-admin", Role: string(dto.UserRoleAdmin)}
	gate := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]dto.AdminBulkDisableResult, 2)
	errs := make([]error, 2)
	targets := []string{"bulk-admin-a", "bulk-admin-b"}
	for i := range targets {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-gate
			results[idx], errs[idx] = svc.AdminBulkDisableUsers(context.Background(), actor, []string{targets[idx]})
		}(i)
	}
	close(gate)
	wg.Wait()
	disabled := results[0].Disabled + results[1].Disabled
	activeAdmins, err := repo.CountActiveAdminsExcept("")
	if err != nil {
		t.Fatal(err)
	}
	if disabled != 1 || activeAdmins != 1 || suspended != 1 {
		t.Fatalf("concurrent bulk disable must keep one active admin: disabled=%d active=%d suspended=%d results=%+v errs=%v", disabled, activeAdmins, suspended, results, errs)
	}
}

func TestAdminBulkDisableUsersAuditFailureRollsBackSuspend(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := repository.NewStore(store)
	now := kernel.Now()
	target := dto.User{ID: "audit-user", Username: "audit-user", Role: dto.UserRoleUser, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if _, err := repo.SaveUser(target); err != nil {
		t.Fatal(err)
	}
	if err := store.Callback().Create().Before("gorm:create").Register("test_fail_bulk_audit", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "admin_audit_events" {
			tx.AddError(errors.New("audit storage unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Callback().Create().Remove("test_fail_bulk_audit") })
	suspendCalls, stopCalls := 0, 0
	svc := New(store, Deps{
		SuspendUserRunsTx: func(context.Context, *gorm.DB, string) ([]string, error) {
			suspendCalls++
			return []string{"run-audit"}, nil
		},
		StopUserRuns: func(context.Context, string, []string) error {
			stopCalls++
			return nil
		},
	})
	result, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "actor-admin", Role: string(dto.UserRoleAdmin)}, []string{"audit-user"})
	if err == nil || result.Disabled != 0 {
		t.Fatalf("audit failure must propagate error and roll back: result=%+v err=%v", result, err)
	}
	if stopCalls != 0 {
		t.Fatalf("rolled back transaction must not notify stop: %d", stopCalls)
	}
	if suspendCalls != 1 {
		t.Fatalf("suspend callback runs inside tx; expect single attempted call: %d", suspendCalls)
	}
	user, ok, err := repo.GetUserByID("audit-user")
	if err != nil || !ok || user.Status != dto.UserStatusActive {
		t.Fatalf("audit failure must roll back disable: user=%+v ok=%v err=%v", user, ok, err)
	}
}

func TestBulkDisableUsersPropagatesTxError(t *testing.T) {
	t.Run("事务内暂停运行或吊销会话失败必须向上返回错误并整批回滚", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		repo := repository.NewStore(store)
		now := kernel.Now()
		for _, user := range []dto.User{
			{ID: "admin-actor", Username: "admin-actor", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
			{ID: "bulk-u1", Username: "bulk-u1", Role: dto.UserRoleUser, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
			{ID: "bulk-u2", Username: "bulk-u2", Role: dto.UserRoleUser, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
		} {
			if _, err := repo.SaveUser(user); err != nil {
				t.Fatal(err)
			}
		}
		sentinel := errors.New("suspend runs tx boom")
		stopCalls, clearCalls := 0, 0
		svc := New(store, Deps{
			SuspendUserRunsTx: func(_ context.Context, _ *gorm.DB, userID string) ([]string, error) {
				if userID == "bulk-u2" {
					return nil, sentinel
				}
				return []string{"run-" + userID}, nil
			},
			StopUserRuns: func(context.Context, string, []string) error {
				stopCalls++
				return nil
			},
			ClearSessionCache: func(context.Context, string) error {
				clearCalls++
				return nil
			},
		})
		res, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "admin-actor", Role: string(dto.UserRoleAdmin)}, []string{"bulk-u1", "bulk-u2"})
		if !errors.Is(err, sentinel) || res.Disabled != 0 {
			t.Fatalf("expected sentinel tx error and zero disabled, got res=%+v err=%v", res, err)
		}
		if stopCalls != 0 || clearCalls != 0 {
			t.Fatalf("rolled back tx must not invoke post-commit hooks: stop=%d clear=%d", stopCalls, clearCalls)
		}
		for _, id := range []string{"bulk-u1", "bulk-u2"} {
			user, ok, getErr := repo.GetUserByID(id)
			if getErr != nil || !ok || user.Status != dto.UserStatusActive {
				t.Fatalf("user %s must remain active after rollback: user=%+v ok=%v err=%v", id, user, ok, getErr)
			}
		}

		// 吊销会话事务错误同样必须向上透传且不产生部分成功。
		revokeSentinel := errors.New("revoke session tx boom")
		svcRevoke := New(store, Deps{
			RevokeUserSessions: func(_ context.Context, _ *gorm.DB, userID string) error {
				if userID == "bulk-u2" {
					return revokeSentinel
				}
				return nil
			},
		})
		res, err = svcRevoke.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "admin-actor", Role: string(dto.UserRoleAdmin)}, []string{"bulk-u1", "bulk-u2"})
		if !errors.Is(err, revokeSentinel) || res.Disabled != 0 {
			t.Fatalf("expected revoke tx error and zero disabled, got res=%+v err=%v", res, err)
		}
		if u1, ok, getErr := repo.GetUserByID("bulk-u1"); getErr != nil || !ok || u1.Status != dto.UserStatusActive {
			t.Fatalf("bulk-u1 must roll back on revoke error: user=%+v ok=%v err=%v", u1, ok, getErr)
		}
	})

	t.Run("命中最后活跃管理员保护时必须返回403并回滚整批", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		repo := repository.NewStore(store)
		now := kernel.Now()
		for _, user := range []dto.User{
			{ID: "only-admin", Username: "only-admin", Role: dto.UserRoleAdmin, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
			{ID: "normal-user", Username: "normal-user", Role: dto.UserRoleUser, Status: dto.UserStatusActive, CreatedAt: now, UpdatedAt: now},
		} {
			if _, err := repo.SaveUser(user); err != nil {
				t.Fatal(err)
			}
		}
		svc := New(store, Deps{})
		res, err := svc.AdminBulkDisableUsers(context.Background(), dto.Actor{ID: "external-admin", Role: string(dto.UserRoleAdmin)}, []string{"normal-user", "only-admin"})
		appErr, ok := err.(*kernel.AppError)
		if !ok || appErr.Status != kernel.CodeForbidden || res.Disabled != 0 {
			t.Fatalf("last admin guard must return 403 and roll back batch: res=%+v err=%#v", res, err)
		}
		for _, id := range []string{"normal-user", "only-admin"} {
			user, found, getErr := repo.GetUserByID(id)
			if getErr != nil || !found || user.Status != dto.UserStatusActive {
				t.Fatalf("user %s must stay active when batch hits last admin guard: user=%+v found=%v err=%v", id, user, found, getErr)
			}
		}
	})
}
