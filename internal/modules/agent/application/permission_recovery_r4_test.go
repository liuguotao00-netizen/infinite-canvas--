package application

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

type countingUserGuard struct {
	active bool
	calls  atomic.Int64
}

func (g *countingUserGuard) IsUserActive(_ context.Context, _ string) (bool, error) {
	g.calls.Add(1)
	return g.active, nil
}

// TestSessionAccessUsesLightweightCheckProjectAccessAndDistinguishesDBErrorFromConflict 验证：
//  1. SessionAccess 优先走轻量 CheckProjectAccess，绝不装载全画布 GetProject；
//  2. 版本 CAS 乐观锁冲突返回 409 idempotency_key_conflict；
//  3. 底层数据库错误如实透传（不伪装为 409）。
func TestSessionAccessUsesLightweightCheckProjectAccessAndDistinguishesDBErrorFromConflict(t *testing.T) {
	ports, _, _, baseCanvas, _, _ := newTestPorts()
	accessCanvas := &accessCheckingFakeCanvas{fakeCanvas: baseCanvas}
	ports.Workspace.Canvas = accessCanvas
	_, svc := newTestService(t, ports)
	ctx := context.Background()

	// 1. 读与写权限均调用轻量 CheckProjectAccess，GetProject 为 0 次。
	saved, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c-perm", Mode: "auto", Version: 0, MaxCreditsMicrocredits: 200_000_000,
	}, true)
	if err != nil || saved.Version != 1 || saved.Mode != "auto" {
		t.Fatalf("save permission failed: saved=%+v err=%v", saved, err)
	}
	if accessCanvas.accessCalls != 1 || accessCanvas.projectCalls() != 0 {
		t.Fatalf("expected CheckProjectAccess=1 GetProject=0, got %d/%d", accessCanvas.accessCalls, accessCanvas.projectCalls())
	}

	// 2. 使用过期 Version=0 再次保存触发 CAS 冲突，必须返回 409 idempotency_key_conflict。
	_, conflictErr := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c-perm", Mode: "read_only", Version: 0,
	}, true)
	var appErr *kernel.AppError
	if !errors.As(conflictErr, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonIdempotencyKeyConflict {
		t.Fatalf("expected 409 idempotency_key_conflict on stale version, got %#v", conflictErr)
	}

	// 3. 注入底层 DB 错误，必须如实向上返回底层错误（绝不能误包装成 409）。
	dbBoom := errors.New("db connection dropped")
	const cbName = "test_inject_permission_db_error"
	if err := svc.store.DB().Callback().Update().Before("gorm:update").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "agent_session_permissions" {
			_ = tx.AddError(dbBoom)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.store.DB().Callback().Update().Remove(cbName) }()

	_, dbErr := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c-perm", Mode: "read_only", Version: 1,
	}, true)
	if dbErr == nil || !errors.Is(dbErr, dbBoom) {
		t.Fatalf("expected raw db error propagated, got %#v", dbErr)
	}
	var wrongConflict *kernel.AppError
	if errors.As(dbErr, &wrongConflict) && wrongConflict.Status == 409 {
		t.Fatalf("underlying db error must not be masked as 409: %#v", wrongConflict)
	}
}

// TestRecoveryScanCachesAccountActivePerUserInSinglePass 验证单轮恢复扫描按 userID 缓存 accountActive 去重，
// 同一用户拥有多个活跃 Run 和多张待恢复卡片时，UserActive 仅查库 1 次。
func TestRecoveryScanCachesAccountActivePerUserInSinglePass(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	guard := &countingUserGuard{active: true}
	ports.Governance.UserGuard = guard
	_, svc := newTestService(t, ports)
	ctx := context.Background()

	futureLease := time.Now().UTC().Add(10 * time.Minute)
	for i, id := range []string{"run-rec-1", "run-rec-2", "run-rec-3"} {
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.ID = id
			run.IdempotencyKey = "idem-" + id
			run.UserID = "u-dup"
			run.ProjectID = "p1"
			run.ConversationID = "c-rec-" + string(rune('a'+i))
			run.LeaseOwner = "other-node"
			run.LeaseEpoch = 1
			run.LeaseExpiresAt = &futureLease
		})
	}
	// 同时写入 2 张同用户的待恢复卡片（pending 过期）。
	for _, intentID := range []string{"intent-rec-1", "intent-rec-2"} {
		seedActionCard(t, svc, intentID, "u-dup", "p1", "c-rec-card", "canvas", "waiting", "pending")
		if err := svc.store.DB().WithContext(ctx).Table("agent_approvals").
			Where("id = ?", "approval-"+intentID).
			Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
	}

	guard.calls.Store(0)
	svc.scanActiveRuns(ctx)
	if got := guard.calls.Load(); got != 1 {
		t.Fatalf("expected UserActive called once for duplicate user in single scan pass, got %d", got)
	}
}
